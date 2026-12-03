package core

import (
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// A small, believable project for trying Troy out: `troy demo` adds it, and the app's
// screenshots are made from it. It exercises every feature once: sub-tasks, a blocked
// task, two agents whose work overlaps, a superseded decision and a pair of conflicting ones.

// DemoLanguage is the language the demo project is written in.
type DemoLanguage int

const (
	DemoEnglish DemoLanguage = iota
	DemoKorean
)

// DemoProjectName is the name the demo project gets in the given language.
func DemoProjectName(language DemoLanguage) string {
	if language == DemoKorean {
		return "망고 노트 (예시)"
	}
	return "Mango Notes (demo)"
}

// SeedDemoData adds the demo project and returns it. Calling it again returns the project that
// is already there. The store's agent label is put back as it was. The records are dated over
// the ten days before the store's clock (two tasks claimed about 2 hours 40 minutes ago), so
// the project reads like work in progress rather than like one moment.
func SeedDemoData(store *Store, language DemoLanguage) (Project, error) {
	name := DemoProjectName(language)
	if existing, err := store.ResolveProject(name, "", false); err == nil {
		return existing, nil
	}

	t := func(english, korean string) string {
		if language == DemoKorean {
			return korean
		}
		return english
	}
	original := store.Agent()
	defer store.SetAgent(original)

	project, err := store.CreateProject(
		name,
		t("A note-taking app getting an offline mode. Example data: edit or delete it freely.",
			"오프라인 모드를 만드는 노트 앱. 예시 데이터이니 자유롭게 고치거나 지우세요."),
		nil)
	if err != nil {
		return Project{}, err
	}
	projectID := project.ID

	// One record of the demo. The zero value of a field is its default: status open, agent
	// "claude-code/a3f", no parent.
	type entry struct {
		kind   RecordKind
		title  string
		body   string
		tags   []string
		paths  []string
		status RecordStatus
		by     string
		parent int64
		links  []LinkDraft
		// How long ago it was made, last changed (zero: when it was made) and, for a task in
		// progress, claimed.
		made, touched, claimed time.Duration
		// The last record: its transaction also dates the whole demo, so seeding stays one
		// write for the project and one per record.
		last bool
	}
	const day = 24 * time.Hour
	var ages []demoAge
	// The first failure; every later add is skipped.
	var failure error
	add := func(e entry) int64 {
		if failure != nil {
			return 0
		}
		agent := e.by
		if agent == "" {
			agent = "claude-code/a3f"
		}
		store.SetAgent(agent)
		draft := RecordDraft{
			ProjectID: projectID, Kind: e.kind, Title: e.title, Body: e.body, Tags: e.tags, Paths: e.paths,
			Status: e.status, Links: e.links,
		}
		if e.parent != 0 {
			draft.Parent = &e.parent
		}
		age := demoAge{made: e.made, touched: e.touched, claimed: e.claimed}
		var then func(db *sqlitedb.DB, id int64) error
		if e.last {
			then = func(db *sqlitedb.DB, id int64) error {
				age.id = id
				return store.backdateDemo(db, projectID, append(ages, age))
			}
		}
		saved, err := store.createThen(draft, then)
		if err != nil {
			failure = err
			return 0
		}
		age.id = saved.Record.ID
		ages = append(ages, age)
		return saved.Record.ID
	}

	offline := add(entry{
		kind: KindTask, title: t("Ship offline mode", "오프라인 모드 출시"),
		body: t("Notes must stay editable with no network and sync when it returns.\n\nDone when a note edited on a plane shows up on the laptop after landing, with nothing lost.",
			"네트워크가 없어도 노트를 고칠 수 있고, 연결되면 동기화되어야 한다.\n\n완료 조건: 비행기에서 고친 노트가 착륙 뒤 노트북에 빠짐없이 나타난다."),
		tags: []string{"offline", "v2"},
		made: 10*day + 3*time.Hour + 17*time.Minute})

	benchmark := add(entry{
		kind: KindNote, title: t("Benchmark: SQLite against one file per note", "벤치마크: SQLite 대 노트별 파일"),
		body: t("10,000 notes on an iPhone 13.\n\n| | open app | search |\n|---|---|---|\n| SQLite (WAL) | 180 ms | 12 ms |\n| JSON files | 2.4 s | 900 ms |",
			"iPhone 13, 노트 10,000개.\n\n| | 앱 열기 | 검색 |\n|---|---|---|\n| SQLite (WAL) | 180 ms | 12 ms |\n| JSON 파일 | 2.4초 | 900 ms |"),
		tags: []string{"storage", "benchmark"}, by: "codex/7c1",
		made: 8*day + 5*time.Hour + 42*time.Minute})

	jsonFiles := add(entry{
		kind: KindDecision, title: t("Store each note as a JSON file", "노트마다 JSON 파일로 저장"),
		body: t("Simple to inspect and to back up.", "들여다보기 쉽고 백업도 쉽다."),
		tags: []string{"storage"}, by: "app",
		made: 9*day + 6*time.Hour + 8*time.Minute})

	sqlite := add(entry{
		kind: KindDecision, title: t("Use SQLite with WAL for local storage", "로컬 저장소는 SQLite WAL 사용"),
		body: t("One file, atomic writes, and full-text search for free. The benchmark settled it: opening the app is 13 times faster.",
			"파일 하나, 원자적 쓰기, 전문 검색까지 덤으로 얻는다. 벤치마크가 결론을 냈다: 앱 열기가 13배 빠르다."),
		tags: []string{"storage"},
		links: []LinkDraft{
			{To: benchmark, Relation: DerivedFrom},
			{To: jsonFiles, Relation: Supersedes, Note: t("too slow at 10,000 notes", "노트 10,000개에서 너무 느림")},
		},
		made: 8*day + 2*time.Hour + 31*time.Minute})

	pickDatabase := add(entry{
		kind: KindTask, title: t("Pick the local database", "로컬 데이터베이스 선정"),
		body: t("Outcome: SQLite with WAL. See the decision and the benchmark.", "결과: SQLite WAL. 결정과 벤치마크 참고."),
		tags: []string{"storage"}, status: StatusDone, by: "codex/7c1", parent: offline,
		links: []LinkDraft{{To: sqlite, Relation: RelatesTo}},
		made:  9*day + 5*time.Hour + 54*time.Minute, touched: 8*day + 1*time.Hour + 12*time.Minute})

	sync := add(entry{
		kind: KindTask, title: t("Local-first sync engine", "로컬 우선 동기화 엔진"),
		body: t("Every device writes to its own database first and exchanges changes later.\n\n- [x] change log table\n- [ ] push and pull\n- [ ] retry with backoff",
			"기기마다 자기 데이터베이스에 먼저 쓰고 변경분을 나중에 주고받는다.\n\n- [x] 변경 기록 테이블\n- [ ] 올리기와 내려받기\n- [ ] 간격을 늘려 가며 재시도"),
		tags: []string{"sync"}, paths: []string{"App/Sync"}, status: StatusDoing, by: "claude-code/a3f", parent: offline,
		links: []LinkDraft{{To: pickDatabase, Relation: DependsOn}},
		made:  7*day + 4*time.Hour + 3*time.Minute, touched: 26 * time.Minute, claimed: 2*time.Hour + 41*time.Minute})

	fieldWins := add(entry{
		kind: KindDecision, title: t("Last writer wins per field, not per note", "노트 단위가 아니라 필드 단위로 마지막 쓰기 우선"),
		body: t("Two devices changing different fields of one note must both keep their change.",
			"두 기기가 한 노트의 서로 다른 필드를 고쳤다면 둘 다 살아남아야 한다."),
		tags: []string{"sync", "conflicts"},
		made: 6*day + 3*time.Hour + 20*time.Minute})

	askUser := add(entry{
		kind: KindDecision, title: t("Keep both versions and ask the user", "두 버전을 모두 남기고 사용자에게 묻기"),
		body: t("Never drop text silently; show a merge sheet.", "글을 말없이 버리지 않는다. 병합 화면을 띄운다."),
		tags: []string{"sync", "conflicts"}, by: "codex/7c1",
		links: []LinkDraft{{To: fieldWins, Relation: ConflictsWith, Note: t("pick one before the resolver is written", "충돌 해결기를 쓰기 전에 하나로 정해야 함")}},
		made:  5*day + 7*time.Hour + 45*time.Minute})

	observation := add(entry{
		kind: KindNote, title: t("People edit the same note on phone and laptop within minutes", "사용자는 몇 분 간격으로 휴대폰과 노트북에서 같은 노트를 고친다"),
		body: t("From 12 support threads in October. Conflicts are the normal case, not an edge case.",
			"10월 고객 문의 12건에서 확인. 충돌은 예외가 아니라 일상이다."),
		tags: []string{"research"}, by: "app", links: []LinkDraft{{To: fieldWins, Relation: RelatesTo}},
		made: 5*day + 5*time.Hour + 2*time.Minute})

	resolver := add(entry{
		kind: KindTask, title: t("Resolve edits made offline on two devices", "두 기기에서 오프라인으로 고친 내용 병합"),
		body: t("Needs the change log from the sync engine.", "동기화 엔진의 변경 기록이 필요하다."),
		tags: []string{"sync", "conflicts"}, paths: []string{"App/Sync/ConflictResolver.swift"}, status: StatusDoing, by: "codex/7c1",
		parent: offline,
		links: []LinkDraft{
			{To: sync, Relation: DependsOn}, {To: askUser, Relation: DerivedFrom}, {To: observation, Relation: RelatesTo},
		},
		made: 4*day + 6*time.Hour + 37*time.Minute, touched: 2*time.Hour + 38*time.Minute, claimed: 2*time.Hour + 38*time.Minute})

	add(entry{
		kind: KindTask, title: t("Queue writes while offline", "오프라인 중 쓰기 대기열"),
		tags: []string{"sync"}, paths: []string{"App/Sync/WriteQueue.swift"}, parent: offline,
		links: []LinkDraft{{To: sync, Relation: DependsOn}},
		made:  4*day + 5*time.Hour + 11*time.Minute})

	add(entry{
		kind: KindTask, title: t("Offline indicator in the toolbar", "툴바에 오프라인 표시"),
		body: t("A small cloud with a slash; tapping it explains what will sync.", "빗금 친 작은 구름. 누르면 무엇이 동기화될지 알려 준다."),
		tags: []string{"ui"}, paths: []string{"App/Toolbar"}, parent: offline,
		made: 3*day + 8*time.Hour + 49*time.Minute})

	add(entry{
		kind: KindResult, title: t("Sync protocol draft v1", "동기화 프로토콜 초안 v1"),
		body: t("```\nPUSH  since=<cursor>  changes=[…]\nPULL  since=<cursor>  -> changes, cursor\n```\nOpen question: how long does the server keep tombstones?",
			"```\nPUSH  since=<cursor>  changes=[…]\nPULL  since=<cursor>  -> changes, cursor\n```\n남은 질문: 서버는 삭제 표식을 얼마나 오래 보관하는가?"),
		tags: []string{"sync"}, links: []LinkDraft{{To: sync, Relation: DerivedFrom}},
		made: 2*day + 6*time.Hour + 14*time.Minute})

	search := add(entry{
		kind: KindTask, title: t("Search across all notes", "노트 전체 검색"), tags: []string{"search"},
		made: 3*day + 4*time.Hour + 26*time.Minute})

	fts := add(entry{
		kind: KindTask, title: t("Index note bodies with FTS5", "FTS5로 노트 본문 색인"),
		tags: []string{"search", "storage"}, paths: []string{"App/Search"}, parent: search,
		links: []LinkDraft{{To: pickDatabase, Relation: DependsOn}},
		made:  3*day + 3*time.Hour + 58*time.Minute})

	add(entry{
		kind: KindNote, title: t("The trigram index misses two-character Korean words", "trigram 색인은 두 글자 한글 낱말을 놓친다"),
		body: t("결제, 검색 and 토큰 are all two characters. Fall back to LIKE for short terms.",
			"결제, 검색, 토큰은 모두 두 글자다. 짧은 검색어는 LIKE로 처리한다."),
		tags: []string{"search"}, by: "codex/7c1", links: []LinkDraft{{To: fts, Relation: RelatesTo}},
		made: 1*day + 20*time.Hour + 5*time.Minute})

	add(entry{
		kind: KindPrompt, title: t("Review a sync change for data loss", "동기화 변경의 데이터 손실 점검"),
		body: t("Read the diff and list every path where a write made on one device can be lost or applied twice. For each, name the test that would catch it.",
			"변경 내용을 읽고, 한 기기의 쓰기가 사라지거나 두 번 적용될 수 있는 경로를 모두 적어 줘. 경로마다 그것을 잡아낼 테스트를 알려 줘."),
		tags: []string{"review"}, by: "app", links: []LinkDraft{{To: resolver, Relation: RelatesTo}},
		made: 1*day + 3*time.Hour + 33*time.Minute})

	add(entry{
		kind: KindTask, title: t("Sync through iCloud Drive", "iCloud Drive로 동기화"),
		body: t("Dropped: no way to merge two edits of the same file.", "중단: 같은 파일을 두 번 고친 것을 합칠 방법이 없다."),
		tags: []string{"sync"}, status: StatusDropped, by: "app", links: []LinkDraft{{To: sync, Relation: RelatesTo}},
		made: 9*day + 8*time.Hour + 40*time.Minute, touched: 7*day + 2*time.Hour + 16*time.Minute})

	add(entry{
		kind: KindTask, title: t("Set up CI", "CI 구성"),
		body: t("Outcome: build and tests run on every push.", "결과: 푸시할 때마다 빌드와 테스트가 돈다."),
		tags: []string{"infra"}, status: StatusDone, by: "codex/7c1",
		made: 9*day + 23*time.Hour + 9*time.Minute, touched: 9*day + 1*time.Hour + 47*time.Minute, last: true})

	if failure != nil {
		return Project{}, failure
	}
	return store.Project(projectID)
}

// demoAge is how old one record of the demo is meant to look.
type demoAge struct {
	id                     int64
	made, touched, claimed time.Duration
}

// backdateDemo spreads the demo over the days before now, inside the transaction of its last
// record: records get the ages they were given, links the time the later of their two records
// was made, the project a moment before its first record. Only the time columns change, which
// the version trigger does not watch, so no version is written and every record stays at its
// first revision.
func (s *Store) backdateDemo(db *sqlitedb.DB, projectID int64, ages []demoAge) error {
	now := s.nowMillis()
	first := now
	for _, age := range ages {
		created := now - age.made.Milliseconds()
		updated := created
		if age.touched != 0 {
			updated = max(now-age.touched.Milliseconds(), created)
		}
		claimed := updated
		if age.claimed != 0 {
			claimed = min(max(now-age.claimed.Milliseconds(), created), updated)
		}
		first = min(first, created)
		_, err := db.Run(
			"UPDATE records SET created_at = ?, updated_at = ?, claimed_at = CASE WHEN claimed_at IS NULL THEN NULL ELSE ? END WHERE id = ?",
			created, updated, claimed, age.id)
		if err != nil {
			return err
		}
	}
	_, err := db.Run(
		"UPDATE links SET created_at = (SELECT max(created_at) FROM records WHERE id IN (links.source_id, links.target_id))\n"+
			"WHERE source_id IN (SELECT id FROM records WHERE project_id = ?)", projectID)
	if err != nil {
		return err
	}
	started := first - (6 * time.Minute).Milliseconds()
	_, err = db.Run("UPDATE projects SET created_at = ?, updated_at = ? WHERE id = ?", started, started, projectID)
	return err
}
