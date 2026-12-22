// The first screen of an empty Troy: what it is for and the three steps to see it work.

import { h } from '../dom.js';
import { icon } from '../icons.js';
import { L } from '../i18n.js';
import { api } from '../api.js';
import { refresh } from '../state.js';
import { invalidate } from '../render.js';
import { navigate } from '../router.js';
import { button } from '../components.js';
import { copy, reportError } from '../actions.js';
import { newProject } from '../editors/project.js';

let loading = false;

async function loadExample() {
  if (loading) return;
  loading = true;
  invalidate();
  try {
    const result = await api.post('/api/demo', { language: L('en', 'ko') });
    refresh();
    navigate({ view: 'now', project: result.project.id, record: null });
  } catch (error) {
    reportError(error);
  }
  loading = false;
  invalidate();
}

/** A command inside a sentence; a click copies it. The same on Windows, macOS and Linux. */
function command(text) {
  return h('button', {
    class: 'inline-command', type: 'button', title: L('Copy this command', '이 명령 복사'),
    onClick: () => copy(text, L('Command copied', '명령을 복사했습니다')),
  }, h('code', null, text));
}

function step(number, title, text) {
  return h('li', { class: 'start-step' },
    h('span', { class: 'start-number', 'aria-hidden': 'true' }, String(number)),
    h('div', null, h('h3', { class: 'start-step-title' }, title), h('p', { class: 'start-step-text' }, text)));
}

export function FirstRunView() {
  return h('div', { class: 'start', key: 'first-run' },
    h('div', { class: 'start-card' },
      h('span', { class: 'brand-mark start-mark' }, icon('troy', { size: 26 })),
      h('h2', { class: 'start-title' }, L('See what your AI agents are doing', 'AI 에이전트가 무엇을 하고 있는지 한눈에')),
      h('p', { class: 'start-lead' }, L('Troy coordinates coding agent sessions that run at the same time. They save their tasks, decisions and findings here as they work, and this page shows you what is in progress, what is blocked and what was decided.',
        'Troy는 동시에 돌아가는 코딩 에이전트 세션을 조율하는 도구입니다. 에이전트가 일하면서 할 일, 결정, 알아낸 것을 여기에 저장하고, 이 화면은 무엇이 진행 중이고 무엇이 막혔으며 무엇이 결정됐는지 보여 줍니다.')),
      h('ol', { class: 'start-steps' },
        step(1, L('Connect an AI client', 'AI 클라이언트 연결'),
          L(['One click below for Claude Code, Codex and others, or in a terminal: ', command('troy connect'), ' lists the clients it found, and ', command('troy connect claude-code'), ' connects one.'],
            ['아래 버튼으로 Claude Code, Codex 등을 클릭 한 번에 연결합니다. 터미널에서는 ', command('troy connect'), '로 찾은 클라이언트를 보고 ', command('troy connect claude-code'), '처럼 하나를 연결합니다.'])),
        step(2, L('Start a session in a repository', '저장소에서 세션 시작'),
          L('Work as usual. The agent creates the project with its first save, named after the folder.', '평소처럼 작업하세요. 에이전트가 처음 저장할 때 폴더 이름으로 프로젝트가 만들어집니다.')),
        step(3, L('Come back here', '여기로 돌아오기'),
          L('This page updates by itself. You will see who is working on what, since when.', '이 화면은 스스로 갱신됩니다. 누가 언제부터 무엇을 하고 있는지 보입니다.'))),
      h('div', { class: 'start-actions' },
        h('a', { class: 'btn primary', href: '#/settings/clients' }, icon('plug'), h('span', { class: 'btn-label' }, L('Connect an AI client', 'AI 클라이언트 연결'))),
        button(L('Load an example project', '예시 프로젝트 불러오기'), { icon: 'eye', busy: loading, onClick: loadExample })),
      h('p', { class: 'start-foot' },
        L('Prefer to start by hand? ', '에이전트 없이 시작하려면 '),
        h('button', { class: 'link-btn', type: 'button', onClick: () => newProject() }, L('Create a project yourself', '프로젝트를 만드세요')),
        L('.', '.'))));
}
