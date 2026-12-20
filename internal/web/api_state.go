package web

import (
	"net/http"
	"runtime"
	"sort"

	"github.com/sjk0503/troy/internal/core"
)

// State: what the app asks first and keeps fresh.

// dataVersion is a number that differs after every change of the database, whoever made it.
// SQLite's own `data_version` moves only for the commits of other connections, so the commits
// of this server's store are counted on top: without them a browser would be told about its own
// write with the number it already has.
func (s *server) dataVersion() (int64, error) {
	others, err := s.store.DataVersion()
	if err != nil {
		return 0, err
	}
	return int64(others) + int64(s.store.SignalsPosted()), nil
}

// GET /api/meta
func (c *call) meta() (answer, error) {
	s := c.server
	version, err := s.dataVersion()
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(metaJSON{
		Version:      s.version,
		OS:           runtime.GOOS,
		DBPath:       s.dbPath,
		UsageLogPath: s.deps.UsageLogPath,
		FTSAvailable: s.store.FTSAvailable(),
		DataVersion:  version,
	})
}

// GET /api/run: the database this server keeps its state file for and the Troy server it shows,
// for a second `troy ui` that found the state file (Running). Only the command line may ask:
// it is the secret of the run that proves the file and the server belong together.
func (c *call) run() (answer, error) {
	if !c.server.fromCommandLine(c.request) {
		return answer{}, &apiError{status: http.StatusForbidden, kind: kindForbidden, message: "Only the troy command line may ask this."}
	}
	return jsonAnswer(runJSON{Database: c.server.dbPath, Remote: c.server.remoteAddress()})
}

// remoteAddress is the address of the Troy server this one forwards to, or "".
func (s *server) remoteAddress() string {
	if s.upstream == nil {
		return ""
	}
	return s.upstream.Address()
}

// GET /api/now: every record in progress in the active projects, oldest claim first, and the
// active projects, most recently active first.
func (c *call) now() (answer, error) {
	s := c.server
	// Read before the data: a change that lands in between is then announced with a higher
	// number and fetched again, never taken for already seen.
	version, err := s.dataVersion()
	if err != nil {
		return answer{}, err
	}
	projects, err := s.store.Projects(false)
	if err != nil {
		return answer{}, err
	}
	names := make(map[int64]string, len(projects))
	for _, project := range projects {
		names[project.Project.ID] = project.Project.Name
	}
	doing, err := s.store.List(core.RecordQuery{
		Statuses: []core.RecordStatus{core.StatusDoing},
		Limit:    core.LimitListLimit,
	})
	if err != nil {
		return answer{}, err
	}
	// The order of the overview's own list: by claim, a record without one by its last change.
	since := func(record core.RecordSummary) int64 {
		if record.ClaimedAt != nil {
			return record.ClaimedAt.UnixMilli()
		}
		return record.UpdatedAt.UnixMilli()
	}
	sort.SliceStable(doing, func(i, j int) bool {
		if a, b := since(doing[i]), since(doing[j]); a != b {
			return a < b
		}
		return doing[i].ID < doing[j].ID
	})
	out := nowJSON{DataVersion: version, Doing: []doingJSON{}, Projects: list(projects, projectSummaryShape)}
	for _, record := range doing {
		// A record of an archived project is not what is going on now.
		if name, active := names[record.ProjectID]; active {
			out.Doing = append(out.Doing, doingJSON{Record: c.shapes.summary(record), ProjectName: name})
		}
	}
	return jsonAnswer(out)
}
