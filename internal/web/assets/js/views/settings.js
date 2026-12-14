// Settings: connecting AI clients, the text to paste into a project's agent instructions,
// language and theme, and the data (where it is, backup, export, the example project).

import { h, cx } from '../dom.js';
import { icon } from '../icons.js';
import { L, languagePreference, setLanguage, withParticle } from '../i18n.js';
import { api, saveFile } from '../api.js';
import { query, refresh, retry } from '../state.js';
import { invalidate } from '../render.js';
import { navigate } from '../router.js';
import { themePreference, setTheme } from '../theme.js';
import { button, counted, loadError, skeleton } from '../components.js';
import { copy, reportError } from '../actions.js';
import { toast } from '../layer.js';
import { everyProject } from '../shell.js';

/** Per client: the message of the last connect or disconnect, and whether one is running. */
const clientNote = new Map();
const clientBusy = new Set();
/** Which "by hand" boxes are open. */
const opened = new Set();
let exportScope = 'all';
let working = '';
let scrolledSection = null;

function toggleOpen(key) {
  if (opened.has(key)) opened.delete(key);
  else opened.add(key);
  invalidate();
}

// MARK: Parts

function section(id, title, lead, ...content) {
  return h('section', { class: 'settings-section', id: `settings-${id}`, 'aria-labelledby': `settings-${id}-title` },
    h('h2', { class: 'settings-title', id: `settings-${id}-title` }, title),
    lead && h('p', { class: 'settings-lead' }, lead),
    content);
}

/** Text to copy, shown as it will be pasted. */
function snippet(text, { label = L('Copy', '복사'), said } = {}) {
  return h('div', { class: 'snippet' },
    h('pre', { class: 'snippet-text', tabindex: 0 }, h('code', null, text)),
    h('button', { class: 'btn small snippet-copy', type: 'button', onClick: () => copy(text, said) }, icon('copy', { size: 14 }), h('span', { class: 'btn-label' }, label)));
}

function choice(label, options, current, onChoose) {
  return h('div', { class: 'setting-row' },
    h('span', { class: 'setting-label', id: `setting-${label}` }, label),
    h('div', { class: 'segmented', role: 'radiogroup', 'aria-label': label }, options.map(([value, text, glyph]) => h('button', {
      class: cx('segment', current === value && 'is-on'), type: 'button', role: 'radio', 'aria-checked': String(current === value), key: value,
      onClick: () => onChoose(value),
    }, glyph && icon(glyph, { size: 14 }), text))));
}

// MARK: Clients

function clientStatus(client) {
  if (client.connected === true) {
    return h('span', { class: 'client-state is-on' }, icon('done', { size: 14 }), L('Connected', '연결됨'));
  }
  if (!client.installed) return h('span', { class: 'client-state' }, L('Not installed', '설치되지 않음'));
  if (client.connected == null) {
    return h('span', { class: 'client-state', title: L('Its settings file could not be read, so Troy cannot tell.', '설정 파일을 읽을 수 없어 Troy가 확인하지 못했습니다.') },
      icon('info', { size: 14 }), L('Cannot tell', '확인할 수 없음'));
  }
  return h('span', { class: 'client-state' }, L('Not connected', '연결되지 않음'));
}

async function toggleClient(client) {
  if (clientBusy.has(client.id)) return;
  clientBusy.add(client.id);
  clientNote.delete(client.id);
  invalidate();
  try {
    const result = await api.post(`/api/clients/${encodeURIComponent(client.id)}/${client.connected === true ? 'disconnect' : 'connect'}`);
    clientNote.set(client.id, { text: result.message, error: false });
  } catch (error) {
    clientNote.set(client.id, { text: error.message, error: true });
  }
  clientBusy.delete(client.id);
  retry('/api/clients');
  invalidate();
}

function clientRow(client, guide) {
  const note = clientNote.get(client.id);
  const busy = clientBusy.has(client.id);
  const manualKey = `manual-${client.id}`;
  const canConnect = client.installed || client.connected === true;
  return h('div', { class: cx('client', client.connected === true && 'is-connected'), key: client.id },
    h('div', { class: 'client-main' },
      h('div', { class: 'client-name' }, client.name),
      h('div', { class: 'client-facts' },
        clientStatus(client),
        client.hasHooks && client.connected === true && h('span', { class: cx('client-state', client.hook && 'is-on') },
          client.hook ? icon('done', { size: 14 }) : icon('info', { size: 14 }),
          client.hook === true ? L('Session-start hook installed', '세션 시작 훅 설치됨')
            : client.hook === false ? L('No session-start hook', '세션 시작 훅 없음') : L('Hook: cannot tell', '훅: 확인할 수 없음'))),
      h('div', { class: 'client-actions' },
        h('button', { class: 'link-btn', type: 'button', 'aria-expanded': String(opened.has(manualKey)), onClick: () => toggleOpen(manualKey) },
          L('By hand', '직접 연결')),
        button(client.connected === true ? L('Disconnect', '연결 해제') : L('Connect', '연결'), {
          small: true, busy, disabled: !canConnect,
          title: canConnect ? null : L(`${client.name} was not found on this computer.`, `이 컴퓨터에서 ${withParticle(client.name, '을', '를')} 찾지 못했습니다.`),
          onClick: () => toggleClient(client),
        }))),
    note && h('p', { class: cx('client-note', note.error && 'is-error'), role: 'status' },
      note.error ? icon('warning', { size: 14 }) : icon('check', { size: 14 }), h('span', null, note.text)),
    // What is left for the person to do themselves, once the client is connected.
    client.id === 'codex' && client.hasHooks && client.connected === true && h('p', { class: 'client-hint' }, icon('info', { size: 14 }),
      h('span', null, L('Codex runs a new hook only after you have reviewed and trusted it: /hooks in the CLI, Review hooks in the app.',
        'Codex는 새 훅을 직접 검토하고 신뢰한 뒤에만 실행합니다. CLI에서는 /hooks, 앱에서는 Review hooks에서 확인하세요.'))),
    client.id === 'claude-code' && guide && client.connected !== false && client.installed && h('div', { class: 'client-hint is-block' },
      icon('info', { size: 14 }),
      h('div', null,
        h('strong', null, L('One more step, yours to take: allow Troy\'s tools.', '직접 해야 할 한 가지: Troy 도구를 허용하세요.')),
        h('p', null, L('Claude Code asks before each call of a tool that no rule allows, and a session nobody watches (claude -p, a delegated worker) is refused instead of asked. Add this rule to ~/.claude/settings.json. Troy never changes your permissions itself.',
          'Claude Code는 규칙으로 허용되지 않은 도구를 호출할 때마다 물어보고, 지켜보는 사람이 없는 세션(claude -p, 위임된 작업)에서는 묻지 않고 거부합니다. 이 규칙을 ~/.claude/settings.json에 추가하세요. Troy는 권한 설정을 직접 바꾸지 않습니다.')),
        snippet(guide.allowRule, { said: L('Permission rule copied', '권한 규칙을 복사했습니다') }))),
    opened.has(manualKey) && h('div', { class: 'client-manual' },
      h('p', { class: 'field-hint' }, client.manual.trim().startsWith('{')
        ? L(`Add this to ${client.name}'s MCP settings file:`, `${client.name}의 MCP 설정 파일에 추가하세요:`)
        : L('Run this in a terminal:', '터미널에서 실행하세요:')),
      snippet(client.manual, { said: L('Copied', '복사했습니다') })));
}

function clientsSection() {
  const clients = query('/api/clients');
  const guide = query('/api/guide').data;
  return section('clients', L('AI clients', 'AI 클라이언트'),
    L('Connecting adds Troy to an AI client\'s list of tools, so the agents you run there read the project\'s state when they start and save what they do. For Claude Code and Codex it also adds a session-start hook, which puts that state in front of the agent before its first turn. Everything stays on this computer: Troy has no account and sends nothing over the network.',
      '연결하면 AI 클라이언트의 도구 목록에 Troy가 추가되어, 그 클라이언트의 에이전트가 시작할 때 프로젝트 현황을 읽고 한 일을 저장합니다. Claude Code와 Codex에는 세션 시작 훅도 함께 추가되어, 에이전트의 첫 응답 전에 현황을 보여 줍니다. 모든 데이터는 이 컴퓨터에만 있으며 Troy는 계정도 네트워크 전송도 없습니다.'),
    clients.data === undefined
      ? (clients.error ? loadError(clients.error, () => retry('/api/clients')) : skeleton(3))
      : h('div', { class: 'clients' }, clients.data.map((client) => clientRow(client, guide))));
}

// MARK: Instructions

function instructionsSection() {
  const guide = query('/api/guide');
  if (guide.data === undefined) {
    return section('instructions', L('For your projects', '프로젝트에 추가'), null, guide.error ? loadError(guide.error, () => retry('/api/guide')) : skeleton(2));
  }
  return section('instructions', L('For your projects', '프로젝트에 추가'),
    L('Connected agents already know when to use Troy. A narrowly scoped prompt can still make one skip saving, so the rule can also live in a project\'s own instructions.',
      '연결된 에이전트는 Troy를 언제 써야 하는지 이미 알고 있습니다. 그래도 범위가 좁은 프롬프트에서는 저장을 건너뛸 수 있으니, 프로젝트 자체 지침에도 규칙을 넣어 둘 수 있습니다.'),
    h('div', { class: 'setting-block' },
      h('div', { class: 'setting-block-head' },
        h('div', null,
          h('h3', { class: 'setting-name' }, L('Agent instructions', '에이전트 지침')),
          h('p', { class: 'field-hint' }, L('Paste into the project\'s AGENTS.md or CLAUDE.md.', '프로젝트의 AGENTS.md나 CLAUDE.md에 붙여 넣으세요.'))),
        h('button', { class: 'link-btn', type: 'button', 'aria-expanded': String(opened.has('instructions')), onClick: () => toggleOpen('instructions') },
          opened.has('instructions') ? L('Hide', '숨기기') : L('Show', '보기')),
        button(L('Copy', '복사'), { icon: 'copy', small: true, onClick: () => copy(guide.data.instructions, L('Agent instructions copied', '에이전트 지침을 복사했습니다')) })),
      opened.has('instructions') && h('pre', { class: 'snippet-text is-tall', tabindex: 0 }, h('code', null, guide.data.instructions))),
    h('div', { class: 'setting-block' },
      h('div', { class: 'setting-block-head' },
        h('div', null,
          h('h3', { class: 'setting-name' }, L('Session-start hook, by hand', '세션 시작 훅 직접 추가')),
          h('p', { class: 'field-hint' }, L('Connecting adds it for you. To add it yourself, merge this into ~/.claude/settings.json or ~/.codex/hooks.json.',
            '연결하면 자동으로 추가됩니다. 직접 추가하려면 ~/.claude/settings.json이나 ~/.codex/hooks.json에 병합하세요.'))),
        h('button', { class: 'link-btn', type: 'button', 'aria-expanded': String(opened.has('hook')), onClick: () => toggleOpen('hook') },
          opened.has('hook') ? L('Hide', '숨기기') : L('Show', '보기')),
        button(L('Copy', '복사'), { icon: 'copy', small: true, onClick: () => copy(guide.data.hook, L('Hook copied', '훅을 복사했습니다')) })),
      opened.has('hook') && h('pre', { class: 'snippet-text is-tall', tabindex: 0 }, h('code', null, guide.data.hook))));
}

// MARK: Appearance

function appearanceSection() {
  return section('appearance', L('Appearance', '화면'), null,
    choice(L('Language', '언어'), [['system', L('Browser', '브라우저 설정')], ['en', 'English'], ['ko', '한국어']], languagePreference(), (value) => setLanguage(value)),
    choice(L('Theme', '테마'), [['system', L('System', '시스템'), 'monitor'], ['light', L('Light', '밝게'), 'sun'], ['dark', L('Dark', '어둡게'), 'moon']],
      themePreference(), (value) => setTheme(value)));
}

// MARK: Data

async function download(path, fallbackName, what) {
  if (working) return;
  working = what;
  invalidate();
  try {
    const file = await api.file(path);
    saveFile(file.blob, file.name || fallbackName);
    toast(L(`Saved ${file.name || fallbackName}.`, `${file.name || fallbackName} 저장됨.`), 'ok');
  } catch (error) {
    reportError(error);
  }
  working = '';
  invalidate();
}

async function addExample() {
  if (working) return;
  working = 'demo';
  invalidate();
  try {
    const known = new Set((everyProject() ?? []).map((item) => item.project.id));
    const result = await api.post('/api/demo', { language: L('en', 'ko') });
    refresh();
    // The server adds the example once; asked again, it answers with the one that is there.
    if (known.has(result.project.id)) toast(L(`"${result.project.name}" is already here. Opened it.`, `"${result.project.name}" 프로젝트가 이미 있어 그대로 열었습니다.`), 'info');
    else toast(L(`Added "${result.project.name}".`, `"${result.project.name}" 프로젝트를 추가했습니다.`), 'ok');
    navigate({ view: 'now', project: result.project.id, record: null });
  } catch (error) {
    reportError(error);
  }
  working = '';
  invalidate();
}

function dataSection() {
  const meta = query('/api/meta');
  const projects = everyProject() ?? [];
  const records = projects.reduce((sum, item) => sum + item.stats.records, 0);
  if (exportScope !== 'all' && !projects.some((item) => String(item.project.id) === exportScope)) exportScope = 'all';
  // In remote mode (troy remote set) the data is the Troy server's, and the paths are on it.
  const server = meta.data?.remote;
  return section('data', L('Data', '데이터'),
    server
      ? L(`Everything is on the Troy server ${server}, in one SQLite database that every connected machine uses. The paths below are on the server.`,
        `모든 데이터는 Troy 서버 ${server}에 있습니다. 연결된 모든 기기가 함께 쓰는 SQLite 데이터베이스 하나이며, 아래 경로는 서버의 경로입니다.`)
      : L('Everything is in one SQLite database on this computer. Removing Troy does not remove it.', '모든 데이터는 이 컴퓨터의 SQLite 데이터베이스 하나에 있습니다. Troy를 지워도 데이터는 남습니다.'),
    meta.data === undefined
      ? (meta.error ? loadError(meta.error, () => retry('/api/meta')) : skeleton(2))
      : [
        h('div', { class: 'setting-block' },
          h('div', { class: 'setting-block-head' },
            h('div', { class: 'setting-grow' },
              h('h3', { class: 'setting-name' }, L('Database', '데이터베이스')),
              h('code', { class: 'data-path' }, meta.data.dbPath),
              h('p', { class: 'field-hint' }, `${counted(projects.length, 'project', '프로젝트')}, ${counted(records, 'record', '기록')}`)),
            button(L('Copy path', '경로 복사'), { icon: 'copy', small: true, onClick: () => copy(meta.data.dbPath, L('Path copied', '경로를 복사했습니다')) }))),
        h('div', { class: 'setting-block' },
          h('div', { class: 'setting-block-head' },
            h('div', { class: 'setting-grow' },
              h('h3', { class: 'setting-name' }, L('Backup', '백업')),
              h('p', { class: 'field-hint' }, L('One complete file, also while agents are working. A copy of the database file made by hand can miss the latest records.',
                '에이전트가 작업 중이어도 전체를 파일 하나로 만듭니다. 데이터베이스 파일을 직접 복사하면 최근 기록이 빠질 수 있습니다.'))),
            button(L('Download a backup', '백업 내려받기'), { icon: 'download', small: true, busy: working === 'backup', onClick: () => download('/api/backup', 'troy-backup.db', 'backup') }))),
        h('div', { class: 'setting-block' },
          h('div', { class: 'setting-block-head' },
            h('div', { class: 'setting-grow' },
              h('h3', { class: 'setting-name' }, L('Export as Markdown', 'Markdown으로 내보내기')),
              h('p', { class: 'field-hint' }, L('One Markdown file with every record and its links, for reading or for moving elsewhere.', '모든 기록과 연결을 담은 Markdown 파일 하나를 만듭니다. 읽거나 다른 곳으로 옮길 때 씁니다.'))),
            h('select', {
              class: 'select export-scope', 'aria-label': L('What to export', '내보낼 범위'), value: exportScope,
              onChange: (event) => {
                exportScope = event.target.value;
                invalidate();
              },
            }, h('option', { value: 'all' }, L('All projects', '모든 프로젝트')),
            projects.map((item) => h('option', { value: String(item.project.id), key: item.project.id }, item.project.name))),
            button(L('Export', '내보내기'), {
              icon: 'download', small: true, busy: working === 'export', disabled: projects.length === 0,
              onClick: () => download(exportScope === 'all' ? '/api/export' : `/api/projects/${exportScope}/export`, 'Troy.md', 'export'),
            }))),
        h('div', { class: 'setting-block' },
          h('div', { class: 'setting-block-head' },
            h('div', { class: 'setting-grow' },
              h('h3', { class: 'setting-name' }, L('Example project', '예시 프로젝트')),
              h('p', { class: 'field-hint' }, L('A small project that shows every kind of record, two agents at work and a collision. Delete it any time.',
                '모든 종류의 기록과 함께 일하는 두 에이전트, 겹치는 작업을 보여 주는 작은 프로젝트입니다. 언제든 지울 수 있습니다.'))),
            button(L('Add the example', '예시 추가'), { icon: 'plus', small: true, busy: working === 'demo', onClick: addExample }))),
        h('dl', { class: 'facts' },
          h('dt', null, L('Usage log', '사용 기록')), h('dd', null, h('code', { class: 'data-path' }, meta.data.usageLogPath)),
          h('dt', null, L('Search index', '검색 색인')), h('dd', null, meta.data.ftsAvailable
            ? L('Full-text index in use.', '전문 색인을 사용 중입니다.')
            : L('Not available in this build; search compares text directly, which is slower on large projects.', '이 빌드에서는 사용할 수 없습니다. 검색이 텍스트를 직접 비교하므로 큰 프로젝트에서는 느려집니다.'))),
      ]);
}

function aboutSection() {
  const meta = query('/api/meta').data;
  const system = { darwin: 'macOS', windows: 'Windows', linux: 'Linux' }[meta?.os] ?? meta?.os ?? '';
  return section('about', L('About', '정보'), null,
    h('div', { class: 'about' },
      h('span', { class: 'brand-mark about-mark' }, icon('troy', { size: 22 })),
      h('div', null,
        h('p', { class: 'about-name' }, 'Troy', meta && h('span', { class: 'about-version' }, L(`version ${meta.version}`, `버전 ${meta.version}`), system && `, ${system}`)),
        meta?.remote && h('p', { class: 'field-hint' }, L(`Server: ${meta.remote}, version ${meta.remoteVersion ?? '?'}`, `서버: ${meta.remote}, 버전 ${meta.remoteVersion ?? '?'}`)),
        h('p', { class: 'field-hint' }, L('Project memory for the AI agents you work with: the tasks, decisions and findings they save as they go, kept in one file on this computer.',
          '함께 일하는 AI 에이전트를 위한 프로젝트 기억입니다. 에이전트가 작업하며 남기는 할 일, 결정, 알아낸 것을 이 컴퓨터의 파일 하나에 모아 둡니다.')),
        h('p', { class: 'field-hint' }, L('MIT License', 'MIT 라이선스')))));
}

export function SettingsView(route) {
  // The sections above the one asked for grow while their content loads.
  const loading = [query('/api/clients'), query('/api/guide'), query('/api/meta')].some((entry) => entry.data === undefined && !entry.error);
  return h('div', {
    class: 'settings', key: 'settings',
    updated: (node) => scrollToSection(node, route.section, loading),
    mounted: (node) => {
      scrolledSection = null;
      scrollToSection(node, route.section, loading);
    },
  },
  clientsSection(),
  instructionsSection(),
  appearanceSection(),
  dataSection(),
  aboutSection());
}

/**
 * Brings the section the address names to the top, once. While the page is still loading
 * the section keeps moving down, so it is brought back until everything has arrived.
 */
function scrollToSection(node, name, loading) {
  if (!name || scrolledSection === name) return;
  const target = node.querySelector(`#settings-${name}`);
  if (!target) return;
  target.scrollIntoView({ block: 'start' });
  if (!loading) scrolledSection = name;
}
