package web

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// One thing a stream sent: an event with its data, or a comment line.
type frame struct {
	event   string
	data    string
	comment string
}

// stream is an open GET /api/events, read in the background.
type stream struct {
	t          *testing.T
	header     http.Header
	frames     chan frame
	ended      chan struct{}
	disconnect context.CancelFunc
}

// How long a test waits for something that should happen. Far more than it takes, so a slow
// machine does not fail the test; a test that expects nothing to happen waits `quiet` instead.
const (
	patience = 10 * time.Second
	quiet    = 300 * time.Millisecond
)

func (h *harness) openStream(edit ...func(*http.Request)) *stream {
	h.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.base+"/api/events", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	request.Header.Set("Authorization", h.authorization())
	request.Header.Set("Accept", "text/event-stream")
	for _, change := range edit {
		change(request)
	}
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		cancel()
		h.t.Fatalf("GET /api/events: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		cancel()
		h.t.Fatalf("GET /api/events: status %d", response.StatusCode)
	}
	s := &stream{t: h.t, header: response.Header, frames: make(chan frame, 100), ended: make(chan struct{}), disconnect: cancel}
	go func() {
		defer close(s.ended)
		defer response.Body.Close()
		reader := bufio.NewReader(response.Body)
		var current frame
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if current != (frame{}) {
					s.frames <- current
				}
				current = frame{}
			case strings.HasPrefix(line, ":"):
				current.comment = strings.TrimSpace(line[1:])
			case strings.HasPrefix(line, "event:"):
				current.event = strings.TrimSpace(line[len("event:"):])
			case strings.HasPrefix(line, "data:"):
				current.data = strings.TrimSpace(line[len("data:"):])
			}
		}
	}()
	h.t.Cleanup(func() {
		cancel()
		<-s.ended
	})
	// Every stream starts with a line that shows it is open.
	if first := s.next(); first.comment != "connected" {
		h.t.Fatalf("the stream starts with %+v, want the comment line", first)
	}
	return s
}

// next is the next frame that is not a keep-alive line.
func (s *stream) next() frame {
	s.t.Helper()
	deadline := time.After(patience)
	for {
		select {
		case got := <-s.frames:
			if got.comment == "keep-alive" {
				continue
			}
			return got
		case <-s.ended:
			s.t.Fatal("the stream ended")
		case <-deadline:
			s.t.Fatal("nothing came on the stream")
		}
	}
}

// change waits for the next `change` event and returns its data version.
func (s *stream) change() int64 {
	s.t.Helper()
	got := s.next()
	if got.event != "change" {
		s.t.Fatalf("got %+v, want a change event", got)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(got.data), &data); err != nil {
		s.t.Fatalf("the data of a change is not JSON: %q", got.data)
	}
	wantKeys(s.t, data, "dataVersion")
	return number(s.t, data, "dataVersion")
}

// silent checks that no event comes for a while.
func (s *stream) silent(why string) {
	s.t.Helper()
	deadline := time.After(quiet)
	for {
		select {
		case got := <-s.frames:
			if got.comment == "keep-alive" {
				continue
			}
			s.t.Fatalf("%s, yet the stream sent %+v", why, got)
		case <-deadline:
			return
		}
	}
}

func (h *harness) dataVersion() int64 {
	h.t.Helper()
	return number(h.t, h.get("/api/meta").ok().object(), "dataVersion")
}

// A poll so rare that only what is announced at once can arrive.
const neverPoll = time.Hour

func TestEventStreamAnnouncesAWriteMadeThroughTheAPIAtOnce(t *testing.T) {
	h := newHarness(t, withTiming(neverPoll, time.Millisecond, time.Hour))
	events := h.openStream()
	if got := events.header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type %q, want text/event-stream", got)
	}
	if events.header.Get("Cache-Control") != "no-store" || events.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the stream's headers: %v", events.header)
	}
	before := h.dataVersion()

	created := h.post("/api/projects", map[string]any{"name": "Shop"}).ok().object()
	if announced := events.change(); announced != h.dataVersion() || announced <= before {
		t.Errorf("announced version %d, the server is at %d and was at %d", announced, h.dataVersion(), before)
	}

	// Every kind of write is announced, and each with the version /api/now then has.
	path := idPath("/api/projects/", number(t, created, "id"))
	writes := []func() reply{
		func() reply { return h.patch(path, map[string]any{"summary": "The web shop"}) },
		func() reply {
			return h.post("/api/records", map[string]any{"projectId": number(t, created, "id"), "kind": "task", "title": "Add the export"})
		},
		func() reply { return h.patch("/api/records/1", map[string]any{"status": "doing"}) },
		func() reply {
			return h.post("/api/records", map[string]any{"projectId": number(t, created, "id"), "kind": "note", "title": "A note"})
		},
		func() reply {
			return h.post("/api/links", map[string]any{"from": 2, "to": 1, "relation": "relates_to"})
		},
		func() reply { return h.delete("/api/links/1") },
		func() reply { return h.delete("/api/records/2") },
		func() reply { return h.delete(path) },
	}
	last := h.dataVersion()
	for index, write := range writes {
		if got := write(); got.status != http.StatusOK && got.status != http.StatusNoContent {
			t.Fatalf("write %d: status %d: %s", index, got.status, got.body)
		}
		announced := events.change()
		if now := number(t, h.get("/api/now").ok().object(), "dataVersion"); announced != now || announced <= last {
			t.Errorf("write %d: announced %d, /api/now says %d, before it was %d", index, announced, now, last)
		}
		last = announced
	}

	// What changes nothing is not announced: a refused write, a write of the same values, a read.
	h.post("/api/projects", map[string]any{"name": ""})
	h.post("/api/projects", map[string]any{"name": "Blog"}).ok()
	events.change()
	settled := h.dataVersion()
	h.patch("/api/projects/2", map[string]any{"name": "Blog"}).ok()
	h.get("/api/now").ok()
	h.get("/api/backup").ok()
	h.get("/api/export").ok()
	events.silent("nothing changed")
	if after := h.dataVersion(); after != settled {
		t.Errorf("reading moved the version from %d to %d", settled, after)
	}
}

func TestEventStreamAnnouncesAWriteByAnotherProcess(t *testing.T) {
	h := newHarness(t, withTiming(20*time.Millisecond, time.Millisecond, time.Hour))
	project := h.project("Shop")
	events := h.openStream()
	// The project was made before the stream opened and after the server started: the
	// stream is told at once, because the browser may have loaded its data in between.
	if first := events.change(); first != h.dataVersion() {
		t.Errorf("on connecting: announced %d, the server is at %d", first, h.dataVersion())
	}
	events.silent("nothing changed since")

	agent := h.outside("claude-code/a3f")
	before := h.dataVersion()
	record := h.save(agent, core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "From an agent", Status: core.StatusDoing})
	announced := events.change()
	if announced <= before || announced != h.dataVersion() {
		t.Errorf("announced %d, the server is at %d and was at %d", announced, h.dataVersion(), before)
	}
	// What the app then reads is the agent's write.
	doing := items(t, h.get("/api/now").ok().object(), "doing")
	if len(doing) != 1 || number(t, member(t, asObject(t, doing[0]), "record"), "id") != record.ID {
		t.Errorf("after the event /api/now lists %v", doing)
	}

	done := core.StatusDone
	if _, err := agent.Update(record.ID, core.RecordPatch{Status: &done}); err != nil {
		t.Fatal(err)
	}
	if next := events.change(); next <= announced {
		t.Errorf("the second change was announced as %d after %d", next, announced)
	}
	events.silent("nothing changed since")
}

func TestABurstOfWritesIsNotAnnouncedWriteByWrite(t *testing.T) {
	const interval = 500 * time.Millisecond
	h := newHarness(t, withTiming(neverPoll, interval, time.Hour))
	events := h.openStream()

	// The example project is twenty writes in a row: the project and its nineteen records.
	started := time.Now()
	before := h.dataVersion()
	h.post("/api/demo", map[string]any{"language": "en"}).ok()
	final := h.dataVersion()
	if final-before != 20 {
		t.Fatalf("the example moved the version by %d, want a burst of writes", final-before)
	}

	// One announcement at once, and the rest of the burst in one more after the interval (on a
	// machine so slow that seeding outlasts the interval, one more per interval). Counted, not
	// timed: when an announcement arrives says little about when it was sent.
	count := 0
	var announced int64
	for announced != final {
		next := events.change()
		if next <= announced {
			t.Errorf("version %d announced after %d", next, announced)
		}
		announced = next
		count++
	}
	if most := 2 + int(time.Since(started)/interval); count > most {
		t.Errorf("%d announcements for one burst of 20 writes within %v, want at most %d", count, time.Since(started), most)
	}
	events.silent("the burst is over and announced")
}

func TestEveryConnectedBrowserIsTold(t *testing.T) {
	h := newHarness(t, withTiming(neverPoll, time.Millisecond, time.Hour))
	first, second := h.openStream(), h.openStream()
	if !eventually(func() bool { return h.server.hub.count() == 2 }) {
		t.Fatalf("%d streams are connected, want 2", h.server.hub.count())
	}
	h.post("/api/projects", map[string]any{"name": "Shop"}).ok()
	if a, b := first.change(), second.change(); a != b || a != h.dataVersion() {
		t.Errorf("the two browsers were told %d and %d, the server is at %d", a, b, h.dataVersion())
	}

	// One goes away: it is forgotten, and the other still hears.
	first.disconnect()
	<-first.ended
	if !eventually(func() bool { return h.server.hub.count() == 1 }) {
		t.Fatalf("%d streams are connected after one left, want 1", h.server.hub.count())
	}
	h.post("/api/projects", map[string]any{"name": "Blog"}).ok()
	second.change()
}

func TestABrowserConnectingAfterNothingChangedIsToldNothing(t *testing.T) {
	h := newHarness(t, withTiming(20*time.Millisecond, time.Millisecond, time.Hour))
	early := h.openStream()
	early.silent("nothing has changed since the server started")
	early.disconnect()
	<-early.ended
	if !eventually(func() bool { return h.server.hub.count() == 0 }) {
		t.Fatal("the stream that left is still counted")
	}

	// A change while nobody listens is told to the next browser that connects.
	h.post("/api/projects", map[string]any{"name": "Shop"}).ok()
	late := h.openStream()
	if announced := late.change(); announced != h.dataVersion() {
		t.Errorf("announced %d, the server is at %d", announced, h.dataVersion())
	}
	// And once told, a third browser hears nothing new.
	h.openStream().silent("everything was announced")
}

func TestKeepAliveLinesKeepTheStreamOpen(t *testing.T) {
	h := newHarness(t, withTiming(neverPoll, time.Millisecond, 30*time.Millisecond))
	events := h.openStream()
	deadline := time.After(patience)
	for count := 0; count < 3; {
		select {
		case got := <-events.frames:
			if got.comment != "keep-alive" {
				t.Fatalf("got %+v, want keep-alive comment lines only", got)
			}
			count++
		case <-deadline:
			t.Fatal("no keep-alive lines came")
		}
	}
	if defaultKeepAlive != 15*time.Second || defaultPollEvery != time.Second || defaultMinInterval != time.Second {
		t.Errorf("the timing of docs/HTTP-API.md: a line every 15 seconds, a look and an event at most about once a second")
	}
}

func TestHeadOfTheEventStreamAnswersAtOnce(t *testing.T) {
	h := newHarness(t)
	head := h.request(http.MethodHead, "/api/events", nil)
	if head.status != http.StatusOK || head.header.Get("Content-Type") != "text/event-stream" || len(head.body) != 0 {
		t.Errorf("HEAD /api/events: status %d, type %q, %d bytes", head.status, head.header.Get("Content-Type"), len(head.body))
	}
	if count := h.server.hub.count(); count != 0 {
		t.Errorf("a HEAD request is counted as %d connected browsers", count)
	}
}

func TestStreamsEndWhenTheServerStops(t *testing.T) {
	h := newHarness(t)
	first, second := h.openStream(), h.openStream()
	h.server.hub.close()
	for _, events := range []*stream{first, second} {
		select {
		case <-events.ended:
		case <-time.After(patience):
			t.Fatal("a stream stayed open after the server stopped")
		}
	}
	// A browser that comes now is turned away, in the error shape.
	h.get("/api/events").wantError(http.StatusServiceUnavailable, kindDatabase)
	// Closing twice is fine (the test's cleanup does).
	h.server.hub.close()
}
