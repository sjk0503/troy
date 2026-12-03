// "What agents see": the text a session-start hook puts in front of an agent for this
// project, with what it costs. It is the same text the server sends, shown as it is.

import { h } from './dom.js';
import { icon } from './icons.js';
import { L } from './i18n.js';
import { api } from './api.js';
import { count } from './format.js';
import { invalidateLayer } from './render.js';
import { closeDialog, openDialog } from './layer.js';
import { button } from './components.js';
import { copy } from './actions.js';

export function showAgentView(project) {
  let brief = null;
  let failure = null;
  api.get(`/api/projects/${project.id}/brief?sessionStart=1`).then((result) => {
    brief = result;
    invalidateLayer();
  }, (error) => {
    failure = error;
    invalidateLayer();
  });
  const id = openDialog({
    label: L('What agents see at session start', '세션 시작 때 에이전트가 보는 내용'),
    size: 'large',
    render: () => h('div', { class: 'dialog-body brief' },
      h('header', { class: 'dialog-head' },
        h('div', null,
          h('h2', { class: 'dialog-title' }, L('What agents see at session start', '세션 시작 때 에이전트가 보는 내용')),
          h('p', { class: 'dialog-sub' }, L(`A connected client puts this text about "${project.name}" in front of the agent before its first turn.`,
            `연결된 클라이언트는 에이전트의 첫 응답 전에 "${project.name}"에 대한 이 텍스트를 보여 줍니다.`))),
        h('button', { class: 'icon-btn', type: 'button', title: L('Close', '닫기'), 'aria-label': L('Close', '닫기'), onClick: () => closeDialog(id) }, icon('close'))),
      failure
        ? h('p', { class: 'form-error', role: 'alert' }, failure.message)
        : brief == null
          ? h('div', { class: 'brief-loading' }, L('Loading…', '불러오는 중…'))
          : [
            h('div', { class: 'brief-cost' },
              h('span', { class: 'brief-tokens' }, L(`about ${count(brief.tokens)} tokens`, `약 ${count(brief.tokens)} 토큰`)),
              h('span', { class: 'field-hint' }, L(`${count(brief.chars)} characters. The token count is estimated from the text size; it is spent once per session.`,
                `${count(brief.chars)}자. 토큰 수는 텍스트 크기로 추정한 값이며 세션마다 한 번 듭니다.`))),
            h('pre', { class: 'brief-text', tabindex: 0, 'data-autofocus': true }, brief.text),
          ],
      h('div', { class: 'dialog-actions' },
        button(L('Close', '닫기'), { onClick: () => closeDialog(id) }),
        button(L('Copy', '복사'), { icon: 'copy', kind: 'primary', disabled: brief == null, onClick: () => copy(brief.text) }))),
  });
}
