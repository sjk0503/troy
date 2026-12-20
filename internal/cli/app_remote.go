package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/web"
)

// The icon's menu in remote mode: what is in progress comes from the server's /api/now, and the
// server's event stream (/api/events) says when to read it again, so that the menu follows the
// server without asking it every few seconds.

// What the menu says when it cannot read the server, besides that it cannot reach it.
var (
	errKeyRefused   = errors.New("the server did not accept the owner key")
	errServerTooOld = errors.New("the server does not serve the app's API")
)

// problemNote is the line the menu shows under the count when the last reading from the server
// at host failed.
func (a *residentApp) problemNote(err error, host string) string {
	var own *web.UpstreamError
	switch {
	case errors.As(err, &own):
		return a.language.L("No owner key for "+host+"; see Settings", host+"의 소유자 키가 없습니다. 설정을 확인하세요")
	case errors.Is(err, errKeyRefused):
		return a.language.L(host+" refused the owner key", host+"이(가) 소유자 키를 거부함")
	case errors.Is(err, errServerTooOld):
		return a.language.L("Update Troy on "+host, host+"의 Troy를 업데이트하세요")
	}
	return a.language.L("Cannot reach "+host, host+"에 연결할 수 없음")
}

// remoteNow is the part of GET /api/now the menu needs.
type remoteNow struct {
	Doing []struct {
		Record struct {
			ID        int64   `json:"id"`
			ProjectID int64   `json:"projectId"`
			Title     string  `json:"title"`
			Holder    *string `json:"holder"`
			UpdatedAt int64   `json:"updatedAt"`
		} `json:"record"`
		ProjectName string `json:"projectName"`
	} `json:"doing"`
}

// remoteInProgress reads the records in progress from the server, most recently changed first,
// as the local menu lists them.
func (a *residentApp) remoteInProgress(upstream web.Upstream) ([]inProgress, error) {
	ctx, cancel := context.WithTimeout(context.Background(), remoteMenuTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/now", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := upstream.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		switch {
		case response.StatusCode == http.StatusUnauthorized:
			return nil, errKeyRefused
		case response.StatusCode == http.StatusNotFound && !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json"):
			return nil, errServerTooOld
		}
		return nil, fmt.Errorf("the server answered %d", response.StatusCode)
	}
	var now remoteNow
	if err := json.NewDecoder(io.LimitReader(response.Body, 32<<20)).Decode(&now); err != nil {
		return nil, err
	}
	list := make([]inProgress, 0, len(now.Doing))
	changed := map[int64]int64{}
	for _, doing := range now.Doing {
		record := doing.Record
		ended := record.Holder != nil && *record.Holder == "ended"
		list = append(list, inProgress{ID: record.ID, ProjectID: record.ProjectID, Title: record.Title, Project: doing.ProjectName, Ended: ended})
		changed[record.ID] = record.UpdatedAt
	}
	sort.SliceStable(list, func(i, j int) bool {
		if a, b := changed[list[i].ID], changed[list[j].ID]; a != b {
			return a > b
		}
		return list[i].ID > list[j].ID
	})
	return list, nil
}

// How long the menu waits before it opens the server's event stream again after it ended, at
// first and at most.
const (
	streamRetryFirst = 5 * time.Second
	streamRetryMost  = time.Minute
	// A stream that brings nothing for this long (the server says something every 15
	// seconds) is taken for dead.
	streamQuiet = 45 * time.Second
)

// watchServer keeps the server's event stream open while ctx lasts and pokes the menu at every
// change it announces, and after the stream was lost (a change may have been missed).
func (a *residentApp) watchServer(ctx context.Context, upstream web.Upstream) {
	wait := streamRetryFirst
	for ctx.Err() == nil {
		started := time.Now()
		heard := a.followEvents(ctx, upstream)
		if ctx.Err() != nil {
			return
		}
		a.poke()
		if heard || time.Since(started) > streamRetryMost {
			wait = streamRetryFirst
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, streamRetryMost)
	}
}

// followEvents reads one event stream until it ends, poking the menu at each change. It
// reports whether the stream was open at all.
func (a *residentApp) followEvents(ctx context.Context, upstream web.Upstream) (opened bool) {
	streaming, cancel := context.WithCancel(ctx)
	defer cancel()
	request, err := http.NewRequestWithContext(streaming, http.MethodGet, "/api/events", nil)
	if err != nil {
		return false
	}
	request.Header.Set("Accept", "text/event-stream")
	response, err := upstream.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return false
	}
	quiet := time.AfterFunc(streamQuiet, cancel)
	defer quiet.Stop()
	lines := bufio.NewScanner(response.Body)
	for lines.Scan() {
		quiet.Reset(streamQuiet)
		if strings.TrimSpace(lines.Text()) == "event: change" {
			a.poke()
		}
	}
	return true
}
