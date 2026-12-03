package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// The event stream (GET /api/events). Every connected browser gets `change` when the database
// changed, with a data version to compare against the one of /api/now.
//
// One watcher serves all of them. A write made through this server is announced at once: the
// store calls back after each of its commits. A write by anyone else (an agent's MCP server,
// the command line) shows only in SQLite's `data_version`, which the watcher compares about once
// a second while at least one browser is connected. Announcements are at least a second apart,
// so a burst of writes becomes one at once and one after it.

const (
	defaultPollEvery   = time.Second
	defaultMinInterval = time.Second
	defaultKeepAlive   = 15 * time.Second
	// How long one write to a browser may take before the stream is given up.
	streamWriteTimeout = 10 * time.Second
)

// hub is the watcher and the browsers it tells.
type hub struct {
	// The current data version: see server.dataVersion.
	version func() (int64, error)
	// How often data_version is compared while a browser is connected.
	pollEvery time.Duration
	// The least time between two announcements.
	minInterval time.Duration

	lock      sync.Mutex
	listeners map[*listener]struct{}
	// The version last announced, or the one at start. A browser that connects when the
	// database has moved past it is told so at once: it may have loaded its data before.
	announced int64
	sentAt    time.Time
	closed    bool

	// Something may have changed, or a browser connected. One pending wake is enough.
	wake chan struct{}
	done chan struct{}
	over chan struct{}
}

// listener is one connected browser. Its channel holds the newest version it has not been
// sent yet; an older one still waiting is replaced, so a slow browser never holds the hub up.
type listener struct {
	changes chan int64
}

func newHub(version func() (int64, error), pollEvery, minInterval time.Duration) *hub {
	if pollEvery <= 0 {
		pollEvery = defaultPollEvery
	}
	if minInterval <= 0 {
		minInterval = defaultMinInterval
	}
	h := &hub{
		version:     version,
		pollEvery:   pollEvery,
		minInterval: minInterval,
		listeners:   map[*listener]struct{}{},
		wake:        make(chan struct{}, 1),
		done:        make(chan struct{}),
		over:        make(chan struct{}),
	}
	if current, err := version(); err == nil {
		h.announced = current
	}
	return h
}

// run is the watcher. It returns when the hub is closed.
func (h *hub) run() {
	defer close(h.over)
	poll := time.NewTicker(h.pollEvery)
	defer poll.Stop()
	// Set while an announcement waits for the minimum interval to pass.
	var later *time.Timer
	var laterC <-chan time.Time
	defer func() {
		if later != nil {
			later.Stop()
		}
	}()
	for {
		select {
		case <-h.done:
			return
		case <-h.wake:
		case <-poll.C:
			if h.count() == 0 {
				continue
			}
		case <-laterC:
			later, laterC = nil, nil
		}
		if wait := h.announce(); wait > 0 && later == nil {
			later = time.NewTimer(wait)
			laterC = later.C
		}
	}
}

// announce tells the browsers when the database has moved since the last announcement. When
// the last one was too recent it returns how long to wait before asking again.
func (h *hub) announce() (wait time.Duration) {
	// With nobody to tell there is nothing to look up. What changes meanwhile is told to the
	// next browser when it connects, because `announced` stays where it is.
	if h.count() == 0 {
		return 0
	}
	current, err := h.version()
	if err != nil {
		return 0
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	if h.closed || len(h.listeners) == 0 || current == h.announced {
		return 0
	}
	if since := time.Since(h.sentAt); since < h.minInterval {
		return h.minInterval - since
	}
	h.announced = current
	h.sentAt = time.Now()
	for one := range h.listeners {
		one.offer(current)
	}
	return 0
}

// offer leaves version for the browser, in place of an older one it has not taken yet.
func (l *listener) offer(version int64) {
	for {
		select {
		case l.changes <- version:
			return
		default:
		}
		select {
		case <-l.changes:
		default:
		}
	}
}

// changed is called after a write of this server's store, on the goroutine that wrote.
func (h *hub) changed() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// join adds a browser. ok is false when the hub is closed.
func (h *hub) join() (one *listener, ok bool) {
	h.lock.Lock()
	if h.closed {
		h.lock.Unlock()
		return nil, false
	}
	one = &listener{changes: make(chan int64, 1)}
	h.listeners[one] = struct{}{}
	h.lock.Unlock()
	// It may have loaded its data before the last write: look now, not at the next poll.
	h.changed()
	return one, true
}

func (h *hub) leave(one *listener) {
	h.lock.Lock()
	delete(h.listeners, one)
	h.lock.Unlock()
}

func (h *hub) count() int {
	h.lock.Lock()
	defer h.lock.Unlock()
	return len(h.listeners)
}

// close ends the watcher and every stream. It returns once the watcher has stopped.
func (h *hub) close() {
	h.lock.Lock()
	already := h.closed
	h.closed = true
	h.lock.Unlock()
	if already {
		return
	}
	close(h.done)
	<-h.over
}

// stream answers GET /api/events: `change` events as they come, and a comment line every
// keepAlive so the connection stays open. It ends when the browser goes away or the server stops.
func (h *hub) stream(w http.ResponseWriter, r *http.Request, keepAlive time.Duration) {
	if r.Method == http.MethodHead {
		// The headers of a stream, and no stream: there is no body to keep open.
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		return
	}
	one, ok := h.join()
	if !ok {
		writeError(w, http.StatusServiceUnavailable, kindDatabase, "Troy is stopping.")
		return
	}
	defer h.leave(one)
	if keepAlive <= 0 {
		keepAlive = defaultKeepAlive
	}

	control := http.NewResponseController(w)
	// The deadline belongs to this stream, not to whatever the connection carries next.
	defer func() { _ = control.SetWriteDeadline(time.Time{}) }()
	send := func(text string) bool {
		_ = control.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
		if _, err := fmt.Fprint(w, text); err != nil {
			return false
		}
		return control.Flush() == nil
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	// A first line at once, so the browser sees the stream open before anything changes.
	if !send(": connected\n\n") {
		return
	}
	beat := time.NewTicker(keepAlive)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.done:
			return
		case version := <-one.changes:
			data, _ := json.Marshal(changeJSON{DataVersion: version})
			if !send("event: change\ndata: " + string(data) + "\n\n") {
				return
			}
		case <-beat.C:
			if !send(": keep-alive\n\n") {
				return
			}
		}
	}
}
