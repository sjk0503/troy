package serve

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/sjk0503/troy/internal/mcp"
)

// newSessionID is an Mcp-Session-Id: 128 random bits as hex.
func newSessionID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("troy serve: no randomness: " + err.Error())
	}
	return hex.EncodeToString(raw[:])
}

func validSessionID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for index := 0; index < len(value); index++ {
		c := value[index]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// entry is one session: one mcp.Server, never shared with another session. Requests of the
// session run one at a time under lock.
type entry struct {
	lock   sync.Mutex
	server *mcp.Server
	closed bool
	// lastRequest is the Troy-Request value of the last request this session finished, and
	// lastAnswer what it answered (""/false for none): a request that repeats the value gets
	// the same answer again without running (docs/REMOTE.md, "Retries"). Guarded by lock.
	lastRequest string
	lastAnswer  answer
	// lastUsed is guarded by the pool's lock, not this one.
	lastUsed time.Time
}

// answer is what a message was answered with: nothing (a notification: 202) or a JSON reply.
type answer struct {
	answered bool
	reply    string
}

// outcome says how handle ended.
type outcome int

const (
	// ran: the message was run, or answered again from the stored answer.
	ran outcome = iota
	// sessionEnded: the session ended before the message could run.
	sessionEnded
	// tooManyAgents: the session has used as many different Troy-Agent values as it may.
	tooManyAgents
)

// handle runs one message on the session. request is its Troy-Request value ("" for none):
// when it equals that of the last request the session finished, the stored answer is returned
// and nothing runs. It is checked under the session's lock, so a retry that arrives while the
// first try is still running waits for it and then gets its answer.
func (e *entry) handle(place *mcp.Place, agent, request, body string) (answer, outcome) {
	e.lock.Lock()
	defer e.lock.Unlock()
	if e.closed {
		return answer{}, sessionEnded
	}
	if request != "" && request == e.lastRequest {
		return e.lastAnswer, ran
	}
	e.server.SetPlace(place)
	if !e.server.SetAgentOverride(agent) {
		return answer{}, tooManyAgents
	}
	reply, answered := e.server.Handle(body)
	e.lastRequest, e.lastAnswer = request, answer{answered: answered, reply: reply}
	return e.lastAnswer, ran
}

// shut closes the server once, after the request that is running has finished.
func (e *entry) shut() {
	e.lock.Lock()
	defer e.lock.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	e.server.Close()
}

// pool is the sessions of a server, at most max of them.
type pool struct {
	lock     sync.Mutex
	entries  map[string]*entry
	max      int
	idle     time.Duration
	now      func() time.Time
	create   func() *mcp.Server
	closing  sync.WaitGroup
	shutdown bool
}

func newPool(max int, idle time.Duration, now func() time.Time, create func() *mcp.Server) *pool {
	return &pool{entries: map[string]*entry{}, max: max, idle: idle, now: now, create: create}
}

// get returns the session named key and marks it used. When there is none, it starts one if
// start is set (evicting the session unused longest when the pool is full) and otherwise
// returns nil. A session unused for longer than the idle time is gone.
func (p *pool) get(key string, start bool) *entry {
	var ended []*entry
	defer func() { p.finish(ended) }()
	p.lock.Lock()
	defer p.lock.Unlock()
	if p.shutdown {
		return nil
	}
	now := p.now()
	if found := p.entries[key]; found != nil {
		if now.Sub(found.lastUsed) <= p.idle {
			found.lastUsed = now
			return found
		}
		delete(p.entries, key)
		ended = append(ended, found)
	}
	if !start {
		return nil
	}
	for len(p.entries) >= p.max {
		oldestKey := ""
		var oldest *entry
		for name, candidate := range p.entries {
			if oldest == nil || candidate.lastUsed.Before(oldest.lastUsed) {
				oldestKey, oldest = name, candidate
			}
		}
		delete(p.entries, oldestKey)
		ended = append(ended, oldest)
	}
	created := &entry{server: p.create(), lastUsed: now}
	p.entries[key] = created
	return created
}

// end removes the session named key; false when there was none.
func (p *pool) end(key string) bool {
	p.lock.Lock()
	found := p.entries[key]
	delete(p.entries, key)
	p.lock.Unlock()
	if found == nil {
		return false
	}
	found.shut()
	return true
}

// expire ends the sessions unused for longer than the idle time.
func (p *pool) expire() {
	p.lock.Lock()
	now := p.now()
	var ended []*entry
	for key, candidate := range p.entries {
		if now.Sub(candidate.lastUsed) > p.idle {
			delete(p.entries, key)
			ended = append(ended, candidate)
		}
	}
	p.lock.Unlock()
	p.finish(ended)
}

// count is how many sessions are kept.
func (p *pool) count() int {
	p.lock.Lock()
	defer p.lock.Unlock()
	return len(p.entries)
}

// finish closes ended sessions in the background: a session that is in the middle of a long
// tool call must not hold up the request that evicted it. wait waits for them.
func (p *pool) finish(ended []*entry) {
	for _, gone := range ended {
		p.closing.Add(1)
		go func() {
			defer p.closing.Done()
			gone.shut()
		}()
	}
}

// closeAll ends every session, waits for each to finish its request, and refuses new ones.
func (p *pool) closeAll() {
	p.lock.Lock()
	p.shutdown = true
	var ended []*entry
	for key, candidate := range p.entries {
		delete(p.entries, key)
		ended = append(ended, candidate)
	}
	p.lock.Unlock()
	for _, gone := range ended {
		gone.shut()
	}
	p.closing.Wait()
}

// wait waits for the sessions ended in the background so far (tests).
func (p *pool) wait() { p.closing.Wait() }
