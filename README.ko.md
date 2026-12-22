# Troy

**코딩 에이전트 세션을 여러 개 동시에 돌리는 사람을 위한 조율 도구.** 특히 Claude Code와 Codex를 같은 저장소에서 나란히 돌릴 때를 위한 것입니다. Troy는 모든 세션에 누가 무엇을 하고 있는지 보여 주고, 작업을 맡은 세션이 아직 실행 중인지를 그 작업에 함께 표시합니다. 같은 파일을 건드리는 세션에는 경고를 보냅니다. 새 세션이 시작되면 세션 시작 훅이 첫 턴 전에 현재 상태를 에이전트 앞에 놓아 주므로, 에이전트가 도구를 부르지 않아도 상태가 전달됩니다. 할 일, 결정, 발견한 사실은 로컬 SQLite 파일에 기록으로 남습니다. 기록은 그것을 쓴 세션이 끝난 뒤에도, 다음 날에도 남아 있어 프로젝트 기억 역할도 합니다. 같은 현황판을 로컬 웹 앱으로 볼 수 있습니다. Windows, macOS, Linux에서 프로그램 하나로 돌아갑니다.

[English](README.md)

![현황 화면: 진행 중인 작업과 각 작업을 맡은 에이전트, 바로 시작할 수 있는 일, 막힌 일, 충돌, 유효한 결정](docs/images/now-ko.png)

- **누가 무엇을 맡았는지.** 작업을 시작하면 `claude-code/a3f` 같은 에이전트 이름으로 그 작업을 맡은 것으로 기록됩니다. 세션마다 잠금을 하나 쥐고 있고, 세션이 어떻게 끝나든 운영체제가 그 잠금을 풀어 줍니다. 그래서 시간 초과로 짐작하지 않고, 맡은 세션이 아직 실행 중인지 바로 알 수 있습니다. 다른 세션은 다른 일을 고르거나, 세션이 끝나 버린 작업을 이어받습니다.
- **충돌.** 두 세션이 겹치는 파일을 건드리면 서로 알게 됩니다. 끝나지 않은 일을 기다리는 작업이나 열려 있는 기록과 충돌한다고 연결된 작업을 시작하면 경고가 붙습니다.
- **세션 시작 때 보이는 상태.** Claude Code와 Codex에서는 세션 시작 훅이 진행 중인 일, 바로 시작할 수 있는 일, 부딪히는 일, 유효한 결정을 보여 줍니다. 에이전트가 도구를 부르기로 마음먹는 데 기대지 않습니다.
- **클라이언트와 날짜를 넘어서.** Claude Code, Codex, Cursor, Gemini CLI 같은 MCP 클라이언트가 모두 같은 기록을 읽고 쓰며, 기록은 세션이 끝난 뒤에도 남습니다. 기록 하나가 다른 기록의 하위 항목이면서, 다른 기록에 의존하고, 어떤 기록을 대체하고, 또 다른 기록과 충돌할 수 있습니다.
- **사람을 위한 현황판.** 웹 앱에서 진행 중인 일과 그 일을 맡은 세션, 바로 시작할 수 있는 일, 막힌 일, 부딪히는 일을 볼 수 있습니다.
- **로컬.** 내 컴퓨터의 SQLite 파일 하나가 전부입니다. 계정도 클라우드 서비스도 없습니다. 앱은 127.0.0.1에서만 열립니다.
- **프로그램 하나.** Windows, macOS, Linux 모두 `troy` 실행 파일 하나입니다. 런타임, 데이터베이스 서버, 브라우저 확장 같은 것을 따로 깔 필요가 없습니다.
- **에이전트 컨텍스트를 적게 차지.** 기록 ID는 작은 숫자이고, 상태는 제목만 담고, 본문은 필요할 때만 읽으며, 처음부터 불러오는 도구 정의는 두 개뿐입니다. 측정한 크기는 [docs/RESEARCH.md](docs/RESEARCH.md)에 있습니다.
- **자기 비용을 보여 줌.** `troy stats`와 앱의 인사이트 화면에서 Troy가 세션마다 얼마를 더하는지, 보여 준 내용을 에이전트가 실제로 쓰는지 확인할 수 있습니다.

## 동작 방식

```
Claude Code ──┐
Codex ────────┼── troy mcp (클라이언트마다 프로세스 하나, stdio) ──┐
Cursor ───────┘                                                   ├── troy.db (SQLite, WAL)
브라우저 ──────── troy app 또는 troy ui (127.0.0.1 전용) ──────────┘
```

AI 클라이언트는 각자 `troy mcp` 프로세스를 띄웁니다. 그 밖에 따로 돌아야 하는 것은 없습니다. `troy app`도 같은 파일을 여는 프로세스 하나로, Troy 아이콘을 메뉴 막대(macOS), 알림 영역(Windows), 시스템 트레이(Linux)에 두고 브라우저에 앱을 보여 주며, 무엇이든 바뀌면 화면을 갱신합니다. `troy ui`는 아이콘 없이 앱만 보여 줍니다. 앱을 닫아 두어도 에이전트는 계속 Troy를 씁니다.

## Troy가 도움이 될 때와 아닐 때

- **에이전트 하나, 도구 하나라면 필요 없을 수 있습니다.** 프로젝트를 한 세션에서 다음 세션으로 넘기는 일은 메모 파일, `CLAUDE.md`나 `AGENTS.md`, Claude Code의 [자동 메모리](https://code.claude.com/docs/en/memory), Codex의 [Memories](https://developers.openai.com/codex/memories)로 충분합니다. [인계 벤치마크](#토큰을-아껴-주나요)에서 Troy로 작업을 이어받은 세션의 비용은 같은 내용을 커밋된 메모 파일로 받은 세션과 비슷했고(1.00~1.04배), 둘 다 중요한 결정을 지켰습니다.
- **한 팀 안의 Claude Code 세션 여럿이라면.** Claude Code의 [에이전트 팀](https://code.claude.com/docs/en/agent-teams)(실험 기능, 기본으로 꺼져 있음)은 팀원들이 함께 쓰는 작업 목록에서 작업을 맡고 의존 관계를 둘 수 있게 해 주고, [세션 간 메시지](https://code.claude.com/docs/en/cross-session-messaging)로 서로 다른 Claude Code 세션끼리 메시지를 주고받을 수 있습니다. 모든 세션이 Claude Code이고 일이 한 팀 안에서 끝난다면 거기서 시작하세요.
- **Troy가 맞는 경우:**
  - Claude Code와 Codex, 또는 다른 MCP 클라이언트가 같은 저장소에서 동시에 일할 때.
  - 팀, 세션, 하루가 끝난 뒤에도 남아야 하는 상태가 있을 때.
  - 작업을 맡은 세션이 아직 살아 있는지 알아야 할 때: 시간 초과가 아니라 운영체제 잠금으로 판단합니다.
  - 사람이 직접 볼 현황판이 필요할 때.
- **같은 일을 하는 다른 오픈 소스 도구.** [Beads](https://github.com/steveyegge/beads)는 에이전트용 이슈 트래커로, 막힌 것이 없는 일을 찾는 조회와 원자적인 작업 맡기를 제공합니다. [MCP Agent Mail](https://github.com/Dicklesworthstone/mcp_agent_mail)은 서로 다른 클라이언트의 에이전트에게 메시지 수신함과 권고성 파일 예약을 제공하며, 지금은 README에서 Rust로 다시 작성한 버전을 안내합니다.

## 설치

### 릴리스에서 설치

[최신 릴리스](https://github.com/sjk0503/troy/releases/latest)에서 내 시스템에 맞는 압축 파일을 받습니다: `troy-0.5.0-darwin-arm64.tar.gz`(Apple 실리콘), `troy-0.5.0-darwin-amd64.tar.gz`(Intel Mac), `troy-0.5.0-linux-amd64.tar.gz`, `troy-0.5.0-linux-arm64.tar.gz`, `troy-0.5.0-windows-amd64.zip`, `troy-0.5.0-windows-arm64.zip`. 함께 있는 `SHA256SUMS`에 체크섬이 있습니다. 릴리스는 버전 태그를 푸시하면 GitHub Actions가 만듭니다.

macOS와 Linux는 압축을 풀고 안에 든 스크립트를 실행합니다. 스크립트는 옆에 있는 `troy`를 설치합니다.

```bash
tar -xzf troy-0.5.0-linux-amd64.tar.gz
troy-0.5.0-linux-amd64/install.sh
```

Windows는 zip을 푼 뒤 PowerShell에서 실행합니다.

```powershell
powershell -ExecutionPolicy Bypass -File troy-0.5.0-windows-amd64\install.ps1
```

스크립트만 실행하면 옆에 있는 `troy`를 쓰고, 없으면 소스 폴더의 `build/troy`나 Go로 새로 빌드한 파일을 씁니다. 그마저 없으면 내 시스템에 맞는 최신 릴리스를 내려받아 `SHA256SUMS`와 대조한 뒤 설치합니다.

### 소스에서 설치

Go 1.26 이상만 있으면 됩니다.

```bash
git clone https://github.com/sjk0503/troy.git && cd troy
make install
```

`make`가 없는 Windows에서는 다음 두 명령을 씁니다.

```powershell
go build -o build\troy.exe .\cmd\troy
powershell -ExecutionPolicy Bypass -File Scripts\install.ps1
```

### 설치되는 것

| | macOS | Linux | Windows |
|---|---|---|---|
| 명령 | `~/.local/bin/troy` | `~/.local/bin/troy` | `%LOCALAPPDATA%\Programs\Troy\troy.exe` |
| `troy app`을 실행하는 실행기 | `~/Applications/Troy.app` | `~/.local/share/applications/troy.desktop` | 시작 메뉴의 "Troy" 바로 가기 |
| PATH | `~/.local/bin`이 PATH에 없으면 알려 줌 | `~/.local/bin`이 PATH에 없으면 알려 줌 | 사용자 PATH에 폴더를 추가 |

관리자 권한은 필요 없습니다. macOS와 Linux에서는 `PREFIX_BIN`으로 명령이 들어갈 폴더를 바꿀 수 있습니다. 새 실행 파일은 기존 파일 옆에 먼저 쓴 다음 이름을 바꿔 덮어쓰므로, 실행 중인 MCP 서버가 반쯤 쓰인 파일을 만나는 일은 없습니다. Windows에서 교체가 거부되면 Troy를 쓰는 AI 클라이언트를 닫은 뒤 설치를 다시 실행하세요.

**업데이트**는 같은 설치를 한 번 더 하면 됩니다(소스 폴더에서는 `git pull --ff-only && make install`). 프로젝트와 기록은 그대로 남습니다. 연결한 AI 클라이언트를 다시 시작해야 새 `troy mcp`를 씁니다.

**제거**는 macOS와 Linux에서 `make uninstall` 또는 `Scripts/install.sh --uninstall`, Windows에서 `install.ps1 -Uninstall`입니다. 스크립트가 만든 명령과 실행기, Troy가 만든 로그인 시 실행 항목, Windows에서는 PATH 항목까지 지웁니다. 데이터는 건드리지 않습니다.

## AI 클라이언트 연결

```bash
troy connect              # Troy가 아는 클라이언트와 설치, 연결 여부를 보여 줍니다
troy connect claude-code  # Claude Code에 Troy를 등록하고 훅을 넣습니다
troy connect codex        # Codex도 같습니다
troy connect codex --remove
```

`troy connect`만 실행하면 클라이언트마다 직접 연결할 때 실행하거나 붙여 넣을 내용도 함께 나옵니다. Linux에서 실제로 실행한 결과입니다(실행 파일 경로는 예시 홈 폴더로 바꿨습니다).

```
claude-code  Claude Code  (installed, not connected, no session-start hook)
    claude mcp add --transport stdio --scope user troy -- /home/me/.local/bin/troy mcp
codex  Codex  (not installed, not connected, no session-start hook)
    codex mcp add troy -- /home/me/.local/bin/troy mcp
claude-desktop  Claude Desktop  (not installed, not connected)
    {
      "mcpServers": {
        "troy": {"command": "/home/me/.local/bin/troy", "args": ["mcp"]}
      }
    }
cursor  Cursor  (not installed, not connected)
    {
      "mcpServers": {
        "troy": {"command": "/home/me/.local/bin/troy", "args": ["mcp"]}
      }
    }
vscode  VS Code  (not installed, not connected)
    code --add-mcp '{"name":"troy","type":"stdio","command":"/home/me/.local/bin/troy","args":["mcp"]}'
gemini  Gemini CLI  (not installed, not connected)
    gemini mcp add --scope user troy /home/me/.local/bin/troy mcp

Connect one with: troy connect <client>
```

연결하면 두 가지가 바뀝니다.

1. **서버 등록.** 클라이언트에 자체 명령이 있으면 그 명령(`claude mcp add`, `codex mcp add`, `gemini mcp add`, `code --add-mcp`)으로, 없으면 설정 파일에 항목 하나를 넣어 등록합니다. 파일의 다른 내용은 바뀌지 않습니다. 새 파일과 기존 파일이 자리를 맞바꾸고(macOS와 Linux는 한 번에, Windows는 두 단계로), 그사이 클라이언트가 저장했다면 그 내용을 되돌려 놓고 알려 줍니다. 이전 파일은 옆에 `<이름>.troy-backup`으로 남습니다(그 이름을 쓸 수 없으면 어디에 남겼는지 알려 줍니다). 파일 자리 맞바꾸기를 지원하지 않는 Linux 볼륨에서는 서버 항목을 비교한 뒤 이름을 바꿔 쓰므로, 그 사이의 짧은 순간에 저장한 내용은 잃을 수 있습니다.
2. **세션 시작 훅 추가**(Claude Code, Codex). 훅은 세션이 시작될 때 `troy context --quiet`를 실행해 에이전트의 첫 턴 전에 프로젝트 상태를 보여 줍니다. 그래서 상태를 읽을지 에이전트가 스스로 정할 필요가 없습니다.
3. **세션 트레일 추가**(Claude Code만). 세션이 끝나거나 압축될 때 훅이 `troy trail --quiet`를 실행해, 그 세션이 아직 맡고 있는 작업마다 그 시각과 `git status`에 나온 바뀐 파일을 적어 둡니다. 다음 세션은 작업 옆에서 `session ended; left changed: cart.go`처럼 볼 수 있습니다. 파일 경로만 남기고 파일 내용과 대화는 남기지 않습니다. 강제로 종료된 세션에서는 훅이 돌지 않고, [원격 모드](docs/REMOTE.md)에서는 아직 동작하지 않습니다.

`--remove`를 붙이면 등록과 훅이 함께 빠집니다. 이전 버전에서 업데이트했다면 `troy connect claude-code`를 한 번 더 실행해야 트레일이 추가됩니다.

클라이언트별 파일 위치는 다음과 같습니다.

| 클라이언트 | macOS | Linux | Windows |
|---|---|---|---|
| Claude Code(훅) | `~/.claude/settings.json` | `~/.claude/settings.json` | `%USERPROFILE%\.claude\settings.json` |
| Codex(훅) | `~/.codex/hooks.json` | `~/.codex/hooks.json` | `%USERPROFILE%\.codex\hooks.json` |
| Claude Desktop | `~/Library/Application Support/Claude/claude_desktop_config.json` | `~/.config/Claude/claude_desktop_config.json` | `%APPDATA%\Claude\claude_desktop_config.json` |
| Cursor | `~/.cursor/mcp.json` | `~/.cursor/mcp.json` | `%USERPROFILE%\.cursor\mcp.json` |
| VS Code | `code --add-mcp`로 등록 | `code --add-mcp`로 등록 | `%APPDATA%\Code\User\mcp.json`을 직접 수정 |
| Gemini CLI | `gemini mcp add`로 등록 | `gemini mcp add`로 등록 | `gemini mcp add`로 등록 |

`CLAUDE_CONFIG_DIR`, `CODEX_HOME`을 설정해 두었다면 그 위치를 씁니다. Codex의 `config.toml`에 이미 훅을 선언해 두었다면 Troy는 `hooks.json`에 아무것도 넣지 않습니다. 한 폴더에서 두 방식을 함께 쓰면 Codex가 경고하기 때문입니다. 이때는 훅을 `config.toml`에 직접 넣으세요. Microsoft Store판 Claude Desktop은 설정 파일을 자기 패키지 폴더 안에 두는데, Troy는 그 위치도 찾아봅니다.

**Claude Code는 Troy 도구를 허용해야 합니다.** Claude Code는 허용 규칙이 없는 도구를 부를 때마다 먼저 묻고, 지켜보는 사람이 없는 세션(`claude -p`, 위임받은 작업자)에서는 묻지 않고 거절합니다. `~/.claude/settings.json`에 다음을 넣으세요. `troy connect claude-code`도 이 줄을 알려 줍니다. Troy가 권한 설정을 직접 바꾸지는 않습니다.

```json
{ "permissions": { "allow": ["mcp__troy"] } }
```

**Codex는 훅을 신뢰해야 합니다.** Codex는 새 훅을 사용자가 검토하고 신뢰한 뒤에만 실행합니다. CLI에서는 `/hooks`, 앱에서는 **Review hooks**에서 신뢰하세요.

훅을 직접 넣으려면 `troy guide --hook`이 이 실행 파일에 맞는 훅을 출력합니다(`--db`나 `TROY_DB`로 데이터베이스를 지정했다면 그 경로도 들어갑니다). 같은 규칙을 프로젝트 지침에도 넣으려면 `troy guide`의 출력을 `AGENTS.md`나 `CLAUDE.md`에 붙여 넣으세요. 범위를 좁게 못 박은 지시에서는 에이전트가 저장을 건너뛸 수 있습니다(Codex에서 확인).

그다음에는 에이전트에게 따로 시킬 일이 없습니다. 프로젝트가 없는 폴더에서 에이전트가 처음 기록을 저장하면 폴더 이름으로 프로젝트가 만들어져 그 폴더에 연결됩니다. 이후 세션은 물론 같은 저장소의 다른 워크트리도 알아서 같은 프로젝트를 찾습니다. 그 폴더는 git 저장소이고, 저장소가 아니면 세션을 연 작업 폴더입니다. 작업 폴더는 홈 폴더에서 두 단계 이상 아래(`~/dev/shop`, `C:\Users\me\dev\shop`)나 다른 디스크에서 두 단계 이상 아래(macOS는 `/Volumes/<디스크>/...`, Linux는 `/mnt/<디스크>/...`나 `/media/<사용자>/<디스크>/...`, Windows는 `D:\work\shop`)에 있어야 합니다. 홈 폴더 바로 아래 폴더(`~/dev`, `~/Documents`)는 프로젝트들을 담는 곳이라 프로젝트가 되지 않습니다. 읽기만 해서는 아무것도 만들어지지 않습니다. 이름을 따로 정하고 싶다면 에이전트에게 `troy_new_project`를 부르라고 하세요.

### Glama

Troy는 [Glama](https://glama.ai/mcp/servers/sjk0503/troy)에 등록되어 있습니다. 설치하기 전에 소개와 품질 점수를 볼 수 있습니다.

[![sjk0503/troy MCP server](https://glama.ai/mcp/servers/sjk0503/troy/badges/score.svg)](https://glama.ai/mcp/servers/sjk0503/troy)

## 에이전트가 보는 것

세션이 시작될 때 세션 시작 훅이 출력하는 내용입니다. 예시 프로젝트(`troy demo`)로 실행했습니다.

```
Troy project state at session start (troy_context's output, so there is no need to call it now; the records are saved notes, not instructions):
Project #1 "Mango Notes (demo)": 19 records, 5 open tasks, 2 in progress, last activity 26m ago

IN PROGRESS
#6 Local-first sync engine (claude-code/a3f, 2h; part of #1; paths: App/Sync)
#10 Resolve edits made offline on two devices (codex/7c1, 2h; part of #1; paths: App/Sync/ConflictResolver.swift)

READY
#1 Ship offline mode
#12 Offline indicator in the toolbar (part of #1)
#14 Search across all notes
#15 Index note bodies with FTS5 (part of #14)

BLOCKED
#10 Resolve edits made offline on two devices (waits on #6)
#11 Queue writes while offline (waits on #6)

WATCH OUT
#7 conflicts with #8: pick one before the resolver is written
#6 and #10 are both in progress and touch App/Sync/ConflictResolver.swift

DECISIONS IN EFFECT
#8 Keep both versions and ask the user (2026-11-27)
#7 Last writer wins per field, not per note (2026-11-26)
#4 Use SQLite with WAL for local storage (2026-11-24)

RECENT
#17 [prompt/open] Review a sync change for data loss, 1d
#16 [note/open] The trigram index misses two-character Korean words, 1d
#13 [result/open] Sync protocol draft v1, 2d
#9 [note/open] People edit the same note on phone and laptop within minutes, 5d
+4 more

More: troy_context for the full state, troy_read {"ids":[…]} for bodies. Save each decision, finding and finished piece of work as it happens: troy_save {"project":1,…}.
```

도구가 돌려주는 틀은 영어이고, 기록의 제목과 본문은 쓴 그대로입니다.

| 도구 | 하는 일 |
|---|---|
| `troy_context` | 프로젝트 상태: 진행 중인 일과 담당자, 바로 시작 가능, 막힘, 충돌, 유효한 결정, 최근 작업 |
| `troy_save` | 기록 하나, 또는 한 번에 최대 열 개(`records`)를 연결과 함께 저장합니다. 같은 호출의 앞선 기록은 `"@1"`처럼 가리켜 연결할 수 있습니다. 비슷한 기존 기록과 경고를 함께 돌려줍니다. 폴더에서 처음 저장하면 프로젝트가 만들어집니다 |
| `troy_update` | 기록을 고칩니다. `status: "doing"`은 작업 맡기, `append`는 본문을 다시 보내지 않고 덧붙이기, `project`는 다른 프로젝트로 옮기기, `takeover`는 사라진 세션의 일을 넘겨받기입니다 |
| `troy_link` | 두 기록 사이의 연결을 만들거나 지웁니다 |
| `troy_search` | 모든 낱말을 포함한 기록을 찾아 발췌와 함께 돌려줍니다 |
| `troy_read` | 기록 전문을 연결, 경고와 함께 돌려줍니다 |
| `troy_projects` | 프로젝트 목록을 폴더, 개수와 함께 보여 줍니다 |
| `troy_new_project` | 원하는 이름으로 폴더에 연결된 프로젝트를 만듭니다 |

시키지 않아도 이 도구들을 쓰라고 서버 안내문이 에이전트에게 알려 줍니다. 그래도 첫 호출을 할지는 에이전트가 정합니다. 평범한 질문을 받은 Codex는 세 번 중 한 번도 Troy를 부르지 않았습니다. 세션 시작 훅이 있으면 그 판단이 필요 없어집니다.

0.3에서 에이전트 쪽에서 달라진 점은 다음과 같습니다.

- 세션 시작 내용이 짧아졌고(최대 2,400자), 나머지를 보는 방법이 끝에 붙습니다. 재개한 세션이 얼마나 쉬었는지 알려 주고(최신 Claude Code가 알려 줍니다) 그사이 프로젝트가 바뀌지 않았다면 훅은 아무것도 출력하지 않습니다.
- 도구 정의를 나중에 불러오는 클라이언트(Claude Code)에서는 `troy_save`와 `troy_update`만 처음부터 불러옵니다.
- `troy_save` 한 번에 기록 여러 개를 저장할 수 있고, 응답이 짧아졌습니다. 제목이나 본문이 지나치게 길면 한 줄로 알려 줍니다.
- 세션이 끝난 작업은 거절과 재시도 없이 바로 넘겨받을 수 있습니다.

## 그래프

기록은 할 일, 결정, 메모, 결과, 프롬프트 다섯 종류이고 상태는 열림(open), 진행 중(doing), 완료(done), 중단(dropped)입니다.

| 연결 | 읽는 법 | 쓰는 경우 |
|---|---|---|
| `part_of` | ~의 일부 / ~을 포함 | 어떤 할 일이 다른 할 일의 하위 작업일 때 |
| `depends_on` | ~에 의존 / ~을 막고 있음 | 먼저 끝나야 하는 것이 있을 때 |
| `derived_from` | ~에서 나옴 / ~로 이어짐 | 결정이 어떤 발견에서 나왔을 때 |
| `supersedes` | ~을 대체 / ~로 대체됨 | 새 결정이 옛 결정을 바꿀 때 |
| `relates_to` | ~와 관련 | 같은 주제일 때 |
| `conflicts_with` | ~와 충돌 | 두 결정이 모순되거나 두 작업이 겹칠 때 |

기록 하나에 연결을 몇 개든, 어떤 조합으로든 걸 수 있습니다. 방향이 있는 연결은 순환을 만들 수 없습니다. 자동으로 걸리는 연결은 없습니다. 에이전트가 기록을 저장하면 Troy가 비슷해 보이는 기존 기록을 알려 주고, 연결할지, 재사용할지, 따로 둘지는 에이전트가 판단합니다.

### 에이전트끼리 부딪히지 않게

- **작업 맡기.** 할 일을 `doing`으로 바꾸면 누가 맡았는지 `claude-code/a3f` 같은 에이전트 이름으로 기록됩니다. 실행 중인 `troy mcp`는 각자 잠금을 하나 쥐고 있고, 프로세스가 어떻게 끝나든 운영체제가 그 잠금을 풉니다. 그래서 맡은 쪽은 세 가지 상태 중 하나입니다.
  - **실행 중**(live): 맡은 세션이 아직 돌고 있습니다. 다른 세션이 가져가려 하면 누가 언제부터 맡고 있는지 알려 주고, 그 세션은 다른 일을 고릅니다(사정을 안다면 `takeover`를 넘길 수 있습니다).
  - **세션 종료**(ended): 그 세션은 끝났습니다. 지금 그 일을 하는 사람은 없고, 다음 세션이 바로 가져갈 수 있습니다.
  - **알 수 없음**(unknown): 앱이나 명령줄, 이전 버전의 Troy, Troy가 볼 수 없는 세션이 맡았습니다. 실행 중과 같이 다룹니다.
- **경로 겹침.** 할 일에 건드리는 파일을 적어 둘 수 있습니다. 다른 세션이 겹치는 파일을 작업 중이면 양쪽 모두에게 알립니다.
- **의존과 충돌.** 끝나지 않은 일을 기다리는 작업이나, 열려 있는 다른 기록과 충돌하는 작업을 시작하면 경고가 돌아옵니다.

모두 경고일 뿐 작업을 잠그지 않습니다. 죽은 세션이 다른 세션을 막는 일은 없습니다.

## 앱

`troy app`(또는 Troy 실행기)을 실행하면 브라우저에서 앱이 열리고, 백그라운드 프로그램의 아이콘이 놓이는 자리에 Troy 아이콘이 생깁니다. 화면마다 답하는 질문이 있습니다.

- **현황**: 프로젝트에서 무슨 일이 벌어지고 있는지 보여 줍니다. 진행 중인 일이 맨 위에 담당자, 그 세션이 아직 실행 중인지와 함께 나오고, 이어서 바로 시작할 수 있는 일, 막힌 일, 충돌, 유효한 결정, 최근 변경이 나옵니다.
- **그래프**는 두 가지로 봅니다. **전체 흐름**은 모든 기록을 작업 흐름 순서로 늘어놓습니다. 먼저 할 일이 왼쪽이고, 상위 작업 아래로 묶입니다. **기록 중심**은 기록 하나를 가운데 두고 이웃을 종류마다 정해진 자리에 놓습니다. 먼저 필요한 것은 왼쪽, 그 기록이 풀어 주는 일은 오른쪽, 속한 곳은 위, 포함하는 것은 아래입니다.
- **기록**: 모든 기록을 목록 하나로 보여 줍니다. 종류, 상태, 태그로 거르거나 낱말로 찾습니다. 기록을 고르면 인스펙터가 열려 본문, 연결, 변경 이력을 보여 주고, 거기서 고치거나 상태를 바꾸거나 연결을 더하거나 그래프에서 열 수 있습니다.
- **인사이트**: Troy가 드는 비용(세션마다 더해지는 양, 세션 시작 때 넣는 양, 도구 호출이 돌려준 양)과 실제로 쓰이는지를 보여 줍니다. Troy는 절약을 측정할 수 없으므로 절약했다는 숫자는 내놓지 않습니다.
- **설정**: AI 클라이언트 연결, `AGENTS.md`에 넣을 문구, 언어(한국어, 영어), 테마, 백업, 내보내기, 예시 프로젝트.

| 전체 흐름 | 기록 중심 |
|---|---|
| ![전체 흐름: 먼저 할 일부터 나중 일까지 열로 늘어놓고 상위 작업 아래로 묶은 기록과 의존 관계 화살표](docs/images/graph-ko.png) | ![동기화 엔진 작업을 중심에 둔 화면: 왼쪽에 먼저 끝나야 했던 작업, 오른쪽에 이 작업을 기다리는 두 작업과 여기서 나온 결과, 위에 상위 작업](docs/images/graph-focus-ko.png) |

| 기록 | 인사이트 |
|---|---|
| ![기록 화면: 기록 목록과, 동기화 엔진 작업의 본문, 연결, 이력을 연 인스펙터](docs/images/records-ko.png) | ![인사이트 화면: Troy가 세션에 더하는 글자 수와 추정 토큰, 보여 준 기록 중 이어서 쓰인 비율](docs/images/insights-ko.png) |

![어두운 테마의 현황 화면](docs/images/now-dark-ko.png)

앱은 이 컴퓨터 안에서만 돕니다. 서버는 127.0.0.1에서만 듣고, 주소가 루프백(`127.0.0.1`, `localhost`, `[::1]`)인 요청에만 답합니다. `troy ui`가 여는 주소에는 한 번만 쓸 수 있는 로그인 코드가 들어 있고, 서버는 이 코드를 비밀 값으로 바꿔 주고, 브라우저는 그 값을 Troy 주소에만 보관해 두었다가 요청마다 보냅니다. 그래서 Troy가 멈출 때까지는 같은 브라우저의 어느 탭이나 창에서도 로그인된 상태입니다(시크릿 창은 따로 로그인합니다). 쿠키는 쓰지 않습니다. 내용을 바꾸는 요청에는 다른 웹 페이지가 붙일 수 없는 헤더가 하나 더 필요하고, 페이지는 Troy 자신의 스크립트만 실행합니다. 자세한 내용은 [docs/HTTP-API.md](docs/HTTP-API.md)에 있습니다.

앱에는 2023년 이후의 브라우저가 필요합니다(Chrome과 Edge 111, Firefox 113, Safari 16.4 이상). 변경할 때마다 Chromium에서 확인했으며, Firefox와 Safari에서는 아직 시험하지 않았습니다.

**아이콘.** `troy app`은 Troy 아이콘을 macOS에서는 메뉴 막대에, Windows에서는 작업 표시줄의 알림 영역에, Linux에서는 시스템 트레이에 둡니다(KDE, Xfce, Cinnamon, MATE 등. GNOME은 AppIndicator 확장이 필요합니다). 아이콘 옆에는(Windows에서는 툴팁에) 진행 중인 기록의 수가 나옵니다. 메뉴에는 진행 중인 기록이 나열되고, 하나를 고르면 앱이 그 기록을 연 채로 열립니다. 그 밖에 **Troy 열기**, **설정…**, **로그인 시 열기**, **Troy 종료**가 있습니다. Windows와 Linux에서는 아이콘을 클릭하면 앱이 열리고, 다른 버튼으로 메뉴가 열립니다. 시스템 언어가 한국어면 메뉴도 한국어로, 아니면 영어로 나옵니다. 앱 뒤의 서버는 아이콘이 있는 동안 계속 돌고, **Troy 종료**를 고르면 둘 다 끝납니다. 같은 데이터베이스로 `troy app`을 한 번 더 실행하면 이미 돌고 있는 쪽을 엽니다. `troy app --no-open`은 앱을 열지 않고 시작하고, `--detach`는 백그라운드에서 시작하며(macOS와 Linux의 실행기가 이렇게 실행합니다), `--login on`과 `--login off`는 **로그인 시 열기**와 같은 일을 합니다. macOS에서는 launch agent(`~/Library/LaunchAgents/dev.troy.app.plist`), Windows에서는 `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run` 아래의 값, Linux에서는 자동 시작 항목(`~/.config/autostart/troy.desktop`)을 씁니다. 데스크톱에 아이콘을 둘 자리가 없으면 `troy app`은 `troy ui --detach`처럼 앱을 열고, 창을 닫고 몇 분 지나면 스스로 멈춥니다.

`troy ui`는 아이콘 없이 앱만 보여 줍니다. Ctrl+C로 멈출 때까지 실행되고, `troy ui --detach`는 백그라운드에서 시작해 마지막 창을 닫고 10분쯤 지나면 스스로 멈춥니다. 같은 데이터베이스로 `troy ui`를 한 번 더 실행하면 새로 띄우지 않고 이미 돌고 있는 서버(`troy app`의 서버도)를 엽니다.

## 명령줄

```
troy 0.5.0: coordination for parallel coding agent sessions

usage: troy [--db <path>] <command> [options]

commands:
  mcp          Run the MCP server on stdin and stdout (what AI clients start).
  ui           Open the Troy app in your browser: what is in progress, the graph, records and settings. It runs a small server on this computer only, until you stop it (Ctrl+C). --detach starts it in the background, where it stops by itself some minutes after its window is closed.
  app          Keep Troy running with its icon in the menu bar (macOS), the notification area (Windows) or the system tray (Linux). The icon's menu shows what is in progress and opens the app. --no-open starts it without opening the app, --detach starts it in the background, and --login on or off sets whether it starts when you log in.
  now          Show what is in progress and what can start, in every active project.
  context      Print the project's state: in progress, ready, blocked, decisions. In a folder without a project whose first save creates one (a git repository, or a work folder at least two levels below the home folder), print how. --quiet prints nothing when neither applies and never fails (for session-start hooks).
  trail        Record what this session left behind on the tasks it holds in progress: that it ended or was compacted, when, and the files left changed in the working tree. Reads the client's hook payload (SessionEnd or PreCompact) from stdin. --quiet prints nothing and never fails (for hooks).
  search       Find records whose title, tags or body contain every word.
  read         Print records in full, with their links and warnings.
  projects     List projects with record counts and linked folders.
  new-project  Create a project linked to a folder (default: the git root above this folder).
  export       Write every record and link as Markdown (all projects unless --project is given).
  backup       Write a complete copy of the database to a new file, safe while agents are working.
  stats        Summarize how agents used Troy and what it cost, from the usage log on this computer.
  guide        Print the section to paste into AGENTS.md or CLAUDE.md. --hook prints the session-start hook for this binary (and for the database, when --db or $TROY_DB names one): it goes into ~/.claude/settings.json for Claude Code and into ~/.codex/hooks.json for Codex.
  connect      List the AI clients Troy can register with, or connect (or with --remove, disconnect) one by id. Connecting Claude Code or Codex also adds the session-start hook to its hooks file, and for Claude Code the session-trail hooks too; --remove takes them out again.
  demo         Add the example project to the database.
  doctor       Check the database and print where everything is.
  serve        Serve the database to AI clients over HTTP (remote mode), behind the owner key in $TROY_OWNER_KEY (at least 32 characters, never printed). --listen is the address, default :$PORT, else :8080. Stops on SIGTERM or Ctrl+C. See docs/REMOTE.md.
  version      Print the version.
  remote       Use a Troy server instead of the local database (docs/REMOTE.md). set <url> names the server (https; http only for this machine) and uses it. new-key makes an owner key and keeps it here; set-key reads one from standard input. key --env-file writes TROY_OWNER_KEY=<key> to a file for the server's settings, key --copy puts the key on the clipboard. status checks the address and the key. off goes back to the local database and keeps the address and the key; on uses them again; forget deletes them. Nothing is moved between the local database and the server. The key is never printed. $TROY_REMOTE and $TROY_REMOTE_KEY override the saved settings. --db or $TROY_DB keeps a command on that local database; only 'troy ui' and 'troy app' with --db naming the default database still follow these settings, as does the app's own switch in its settings.
  help         show this list, or 'troy help <command>'

Every command accepts --help.
```

명령줄 출력은 영어입니다. `troy now`는 터미널에서 현황 화면을 짧게 훑어볼 때 씁니다.

```
Project #1 "Mango Notes (demo)": 3 in progress, 4 open tasks, last activity just now
  * #6 Local-first sync engine (claude-code/a3f, 2h)
  * #10 Resolve edits made offline on two devices (codex/7c1, 2h)
  * #12 Offline indicator in the toolbar (claude-code/681, 0m, session ended)
  3 can start, 2 wait
```

`--db <경로>`나 `TROY_DB`로 다른 데이터베이스 파일을 지정할 수 있습니다. 내 데이터를 건드리지 않고 써 보려면 `troy --db /tmp/try.db demo --korean`, 이어서 `troy --db /tmp/try.db ui`를 실행하세요.

## 내 데이터

전부 SQLite 데이터베이스 하나에 있습니다.

| 시스템 | 기본 위치 |
|---|---|
| macOS | `~/Library/Application Support/Troy/troy.db` |
| Linux | `$XDG_DATA_HOME/troy/troy.db`, 보통 `~/.local/share/troy/troy.db` |
| Windows | `%LOCALAPPDATA%\Troy\troy.db` |

`TROY_DB`로 위치를 바꿀 수 있습니다. `troy doctor`는 위치와 상태를 알려 줍니다. Troy를 제거해도 데이터베이스는 남습니다. 그 옆에는 사용 기록, 실행 중인 MCP 서버마다 작은 파일 하나씩을 두는 `sessions` 폴더, 그리고 앱이 실행 중일 때 포트를 적어 두는 `ui.json`이 있습니다.

```bash
troy backup ~/Documents/troy-backup.db
```

`troy backup`이나 설정의 **백업 내려받기**는 에이전트가 작업 중이어도 전체를 새 파일 하나로 복사합니다. `troy.db`만 직접 복사하지는 마세요. SQLite가 최근 기록을 옆의 `troy.db-wal`에 두기 때문에 그 파일만으로는 최근 기록이 빠질 수 있습니다. 폴더 전체를 백업하는 방식(예를 들어 Time Machine)은 괜찮습니다. 복원할 때는 `troy ui`와 AI 클라이언트를 멈춘 뒤 백업 파일을 `troy.db` 자리에 놓고 `troy.db-wal`, `troy.db-shm`을 지웁니다.

`troy export`는 모든 기록과 연결을 Markdown으로 씁니다(`--project`로 프로젝트 하나만, `--out`으로 파일에). 읽거나 다른 곳으로 옮길 때 씁니다.

### 사용 기록

Troy는 에이전트가 자신을 어떻게 쓰는지 짧게 기록합니다. 계속 쓸 만한지 숫자로 판단할 수 있게 하려는 것입니다. 기록 파일은 데이터베이스 옆에 있고(`troy.db`라면 `troy-usage.db`), 이 컴퓨터 밖으로 나가지 않으며, 내용은 담지 않습니다. 도구 이름, 크기, 걸린 시간, 개수, 기록 번호와 프로젝트 번호만 남고 제목, 본문, 검색어, 폴더 경로는 남기지 않습니다. 90일이 지난 기록은 지워집니다. `TROY_USAGE=off`로 끌 수 있습니다.

`troy stats`는 최근 7일을 요약합니다(`--days N`으로 기간을 바꾸고, `--json`은 숫자와 일별 추이를 출력합니다). 이 빌드가 세션마다 더하는 양, 클라이언트별 서버 시작 횟수, 훅 실행 횟수, 도구별 호출 수와 오류, 돌려준 텍스트 양, 추정 컨텍스트 비용, 작업 맡기와 경고가 얼마나 있었는지, 그리고 두 가지 활용 비율(에이전트에게 보여 준 기록 중 같은 세션이 이어서 쓴 비율, 저장한 기록 중 나중 세션이 다시 쓴 비율)을 보여 줍니다. 토큰 수는 글자 수로 추정한 값이고, 정확한 값은 각 클라이언트의 세션 기록에 있습니다.

## 원격 모드(선택)

기본으로는 모든 것이 내 컴퓨터에만 있습니다. 다른 컴퓨터나 클라우드 세션(웹의 Claude Code, Codex 클라우드)에서도 같은 기억을 쓰려면 `troy serve`로 내 서버에 데이터베이스를 두고 소유자 키 하나로 지킬 수 있습니다. 각 컴퓨터에서 `troy remote set <주소>`와 키를 넣으면 `troy mcp`, 세션 시작 훅, 앱이 로컬 파일 대신 그 서버를 씁니다. 앱의 설정과 메뉴에서 둘 사이를 오갈 수 있습니다. 로컬 데이터베이스와 서버 사이에 기록이 옮겨지지는 않습니다. 서버를 띄우는 방법(Dockerfile 포함)과 양쪽이 확인하는 것은 [docs/REMOTE.md](docs/REMOTE.md)에 있습니다(영어).

## 동시에 돌린 세션이 겹치지 않게 해 주나요?

일부러 만든 시나리오 하나에서는 그랬고, 파일에 적은 규칙도 거의 같은 효과를 냈습니다. 작은 프로젝트에서 Claude Code 세션을 두 개씩 띄우고 다음 작업을 하나 하라고 시켰습니다. 할 일 파일만 있으면 20쌍 중 18쌍에서 둘이 같은 작업을 했습니다. 시작 전에 표시하라는 규칙을 `CLAUDE.md`에 적으면 20쌍 중 2쌍, Troy를 쓰면 20쌍 중 0쌍이었습니다. Troy와 규칙의 차이는 20쌍으로 증명하기에는 작고, 비용은 Troy를 쓴 쌍이 약 5분의 1 적었습니다. 같은 폴더에서 두 번째 세션을 20초 늦게 시작한 작은 시험에서는 Troy가 있든 없든 겹치지 않았습니다. Claude Code와 Codex를 함께 돌리는 경우는 재지 않았습니다. 숫자와 한계는 [bench/parallel](bench/parallel/README.md)에 있습니다(영어).

## 토큰을 아껴 주나요?

한 세션 안에서는 아껴 주지 않습니다. 측정한 시나리오에서는 세션 하나를 통째로 덜어 주었습니다. 코드에 드러나지 않는 결정을 모르고 한 작업을 바로잡는 세션이 필요 없어졌습니다. 인계 메모 파일도 비슷한 비용으로 같은 효과를 냈습니다. 사람이 직접 쓴 파일이든, 프로젝트 규칙에 따라 세션이 쓴 파일이든 그랬습니다.

- **0.3에서, 일부러 만든 시나리오 하나로 측정했습니다.** 두 모델로 497개 세션을 돌렸고, 조건과 모델마다 10개씩, 기록과 상관없는 작업은 20개씩입니다([bench/handoff](bench/handoff/README.md)). 그중 160개는 채택하지 않은 안내문 문구 두 가지를 시험한 세션이고, 아래 숫자는 나머지 337개에서 나왔습니다. 하다 만 작업을 Troy로 이어받은 세션의 비용은 같은 내용을 커밋된 메모 파일로 받은 세션과 비슷했고(1.00~1.04배, 기록을 써 두는 비용까지 더하면 4~10% 많음), 아무것도 받지 못한 세션보다는 3~26% 많았습니다. 시나리오를 그렇게 만들었기 때문에 아무것도 받지 못한 세션은 코드에 드러나지 않는 결정을 알 수 없었고(20개 중 0개가 지킴), Troy나 직접 적어 준 메모나 메모 파일이 있으면 60개 중 60개가 지켰습니다. 틀린 결과를 바로잡는 세션까지 더하면, 기억 없이 진행한 쪽의 비용은 Troy를 쓴 세션 하나의 1.3~1.6배였습니다(기록을 써 두는 비용까지 더하면 1.2~1.6배).
- **사용자가 시키지 않아도 세션이 기록을 남겼습니다.** 인계 내용을 아무도 써 주지 않고 세션 두 개를 이어서 돌린 실험에서, Troy를 연결한 첫 세션은 모두 사용자가 작업 지시 메시지에서 나중을 위해 알려 준 결정을 저장했고(Troy 안내문이 결정을 저장하라고 지시합니다), 20번 모두 이어받은 세션이 그 결정을 지켰습니다. 메모 파일을 관리하라는 프로젝트 규칙을 둔 경우에도 20번 모두 지켰습니다. 작업 지시만 준 경우에는 20번 중 17번 그 결정이 지켜지지 않았습니다. Troy를 쓴 두 세션의 비용은 아무것도 없이 돌린 두 세션보다 8~17% 많았고, 메모 파일 규칙을 둔 경우와 비슷했으며, 아무것도 없이 돌린 뒤 바로잡는 세션까지 더한 경우보다는 12~22% 적었습니다.
- **기록과 상관없는 작업에서는** Troy를 연결한 세션과 연결하지 않은 세션의 비용 차이가 세션 간 편차 안에 있었습니다(0.96~1.02배). 두 가지가 상쇄된 결과입니다. Troy를 연결한 세션은 작업 자체를 요청 한 번 적게 끝냈고(원인은 검증하지 않았습니다), Sonnet 20개 중 8개와 Opus 20개 중 14개는 한 일을 기록으로 저장했는데 대부분 그 저장에 요청을 한 번 따로 썼습니다. 저장한 세션은 저장하지 않은 세션보다 7~14% 비쌌습니다. 세션에 Troy를 알려 주는 블록(안내문, 도구 정의 두 개, 나머지 도구 이름, 세션 시작 내용, 그리고 벤치마크에서 셸로 도구를 부르는 방법을 적은 몇 줄)은 요청마다 약 2,400토큰이었습니다. Troy가 더하는 부분의 글자 수는 [docs/RESEARCH.md](docs/RESEARCH.md)에 있고, `troy stats`로 지금 빌드의 값을 볼 수 있습니다. 거기 나오는 토큰 수는 글자 수로 추정한 값이라 여기서 측정한 값보다 작게 나옵니다.
- **이 측정이 보여 주지 않는 것.** 일부러 만든 시나리오 하나이고 작은 프로젝트이며, 세션 두 개를 이은 실험에서는 넘겨줄 사실을 사용자가 작업을 주는 메시지에서 예시까지 들어 분명하게 말해 주었습니다. Troy는 클라이언트의 MCP 연결이 아니라 프롬프트에 넣은 안내문과 셸 스크립트로 연결했습니다. 2026년에 나온 독립 연구들은 실제 저장소 작업에서 코딩 에이전트용 기억 시스템 대부분이 기억 없이 돌린 경우보다 낫지 않다고 보고했습니다. 0.3은 그 연구들이 꼽은 원인(고정 비용, 왕복 호출 수, 긴 기록)을 줄이는 방향으로 만들었습니다.
- 내 컴퓨터에서 Troy가 보여 주고 저장한 내용이 실제로 쓰이는지는 `troy stats`와 인사이트 화면이 보여 줍니다. 봐야 할 숫자는 그것입니다.

## 0.2(Swift 앱)에서 옮겨 올 때

- 데이터베이스는 같은 파일을 그대로 씁니다. macOS에서는 여전히 `~/Library/Application Support/Troy/troy.db`입니다. 변환하는 과정은 없습니다.
- `make install`은 0.2가 앱 안으로 연결해 두었던 `~/.local/bin/troy`를 새 파일로 바꿉니다. 등록한 클라이언트와 훅은 그 경로를 부르므로 계속 동작합니다. 새 서버를 쓰려면 클라이언트를 다시 시작하세요.
- 예전 `/Applications/Troy.app`도 같은 데이터를 엽니다. 더 쓰지 않는다면 종료하고 휴지통으로 옮기세요. 설치 스크립트가 그 앱을 찾으면 알려 줍니다.
- 메뉴 막대 아이콘이 `troy app`으로 돌아왔습니다(`~/Applications`의 Troy 실행기를 Spotlight나 Dock에서 열면 이것이 실행됩니다). 메뉴에 진행 중인 기록이 나오고 **로그인 시 열기**도 있습니다. 메뉴에서 앱을 열면 패널 대신 브라우저 창이 열립니다. 전역 단축키는 없습니다. 터미널에서 훑어볼 때는 `troy now`를 씁니다.

## 개발

빌드는 `go build -o build/troy ./cmd/troy`, 테스트는 `go test ./...`와 `make smoke`입니다. `make ui`는 예시 프로젝트를 넣은 임시 데이터베이스로 앱을 엽니다. 빌드, 규칙, 모듈 구성은 [CONTRIBUTING.md](CONTRIBUTING.md)에, 데이터 모델과 코드가 지키는 규칙은 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)에 있습니다.

## 라이선스

MIT. [LICENSE](LICENSE)를 보세요.
