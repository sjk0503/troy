// The link editor: find the other record, then say how the two connect, in plain words
// seen from the record the person started from. A small left-to-right picture shows what
// the choice means: earlier on the left, later on the right, as in the graph.

import { h, s, cx } from '../dom.js';
import { icon, relationGlyph } from '../icons.js';
import { L } from '../i18n.js';
import { api, url } from '../api.js';
import { codePoints } from '../format.js';
import { refresh } from '../state.js';
import { invalidateLayer } from '../render.js';
import { LINK_GROUPS, linkRequest } from '../model.js';
import { closeDialog, openDialog, toast } from '../layer.js';
import { button, kindIcon, recordId, stateGlyph, titleLine } from '../components.js';
import { linkMeaning, linkPhrase, linkSentence } from '../relations.js';
import { projectName } from '../shell.js';

const NOTE_LIMIT = 240;

// The order the choices are offered in: pairs that mirror each other side by side.
const CHOICES = ['needs', 'unblocks', 'partOf', 'contains', 'cameFrom', 'ledTo', 'replaces', 'replacedBy', 'related', 'conflicts'];

const LINE = {
  depends_on: { color: 'var(--rel-depends)', dash: null, arrow: true },
  derived_from: { color: 'var(--rel-derived)', dash: '5 4', arrow: true },
  supersedes: { color: 'var(--rel-supersedes)', dash: '1 5', arrow: true },
  relates_to: { color: 'var(--rel-relates)', dash: '1 5', arrow: false },
  conflicts_with: { color: 'var(--rel-conflict)', dash: null, arrow: false },
};

function connector(relation) {
  const line = LINE[relation];
  return s('svg', { class: 'diagram-line', viewBox: '0 0 64 20', width: 64, height: 20, 'aria-hidden': 'true', static: `connector:${relation}` },
    s('path', {
      d: line.arrow ? 'M2 10H54' : 'M2 10H62', fill: 'none', stroke: line.color, 'stroke-width': 2, 'stroke-linecap': 'round',
      'stroke-dasharray': line.dash,
    }),
    line.arrow && s('path', { d: 'M52 4.5 60 10l-8 5.5', fill: 'none', stroke: line.color, 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }),
    relation === 'conflicts_with' && s('path', { d: 'M27 5l10 10M37 5 27 15', fill: 'none', stroke: line.color, 'stroke-width': 2.4, 'stroke-linecap': 'round' }));
}

/** The picture of a choice: the two records in the order the work flows, or one inside the other. */
function diagram(key, record, other) {
  const group = LINK_GROUPS.find((item) => item.key === key);
  const box = (item, role) => h('div', { class: cx('diagram-box', role === 'this' && 'is-this', !item && 'is-empty') },
    h('span', { class: 'diagram-role' }, role === 'this' ? L('this record', '이 기록') : L('the other record', '상대 기록')),
    h('span', { class: 'diagram-title' }, item ? item.headline : L('not chosen yet', '아직 고르지 않음')));
  if (group.relation === 'part_of') {
    const parentIsThis = group.side === 'below';
    return h('div', { class: 'diagram is-nested' },
      h('div', { class: cx('diagram-box diagram-parent', parentIsThis && 'is-this', !parentIsThis && !other && 'is-empty') },
        h('span', { class: 'diagram-role' }, parentIsThis ? L('this record', '이 기록') : L('the other record', '상대 기록')),
        h('span', { class: 'diagram-title' }, parentIsThis ? record.headline : other ? other.headline : L('not chosen yet', '아직 고르지 않음')),
        box(parentIsThis ? other : record, parentIsThis ? 'other' : 'this')));
  }
  const thisFirst = group.side === 'after' || group.side === 'beside';
  const directed = group.side === 'before' || group.side === 'after';
  return h('div', { class: 'diagram' },
    h('div', { class: 'diagram-side' }, box(thisFirst ? record : other, thisFirst ? 'this' : 'other'), directed && h('span', { class: 'diagram-when' }, L('earlier', '먼저'))),
    connector(group.relation),
    h('div', { class: 'diagram-side' }, box(thisFirst ? other : record, thisFirst ? 'other' : 'this'), directed && h('span', { class: 'diagram-when' }, L('later', '나중'))));
}

/** Opens the editor for a new link from `record` (a record summary). */
export function addLink(record) {
  let choice = 'related';
  let other = null;
  let queryText = '';
  let everywhere = false;
  let hits = null;
  let recent = null;
  let searching = false;
  let note = '';
  let saving = false;
  let failure = '';
  let timer = null;

  api.get(url('/api/records', { project: record.projectId, superseded: 1, limit: 9 })).then((list) => {
    recent = list.filter((item) => item.id !== record.id).slice(0, 8);
    invalidateLayer();
  }, () => {});

  const search = () => {
    clearTimeout(timer);
    const text = queryText.trim();
    if (text === '') {
      hits = null;
      searching = false;
      return;
    }
    searching = true;
    timer = setTimeout(async () => {
      try {
        const found = await api.get(url('/api/search', { q: text, project: everywhere ? null : record.projectId, limit: 12 }));
        if (text !== queryText.trim()) return;
        hits = found.map((hit) => hit.record).filter((item) => item.id !== record.id);
      } catch {
        hits = [];
      }
      searching = false;
      invalidateLayer();
    }, 220);
  };

  let id = 0;
  const close = () => closeDialog(id);
  const canAdd = () => other != null && codePoints(note.trim()) <= NOTE_LIMIT && !saving;

  const add = async () => {
    if (!canAdd()) return;
    saving = true;
    failure = '';
    invalidateLayer();
    try {
      await api.post('/api/links', { ...linkRequest(choice, record.id, other.id), note: note.trim() });
      refresh();
      close();
      toast(L(`Linked #${record.id} and #${other.id}.`, `#${record.id}, #${other.id} 연결됨.`), 'ok');
    } catch (error) {
      saving = false;
      failure = error.message;
      invalidateLayer();
    }
  };

  const resultRow = (item) => h('button', {
    class: 'pick-row', type: 'button', key: `r${item.id}`,
    onClick: () => {
      other = item;
      invalidateLayer();
    },
  },
  stateGlyph(item.status === 'open' ? 'open' : item.status, { stale: item.stale }),
  kindIcon(item.kind),
  titleLine(item, { class: 'pick-title' }),
  everywhere && item.projectId !== record.projectId && h('span', { class: 'pick-project' }, projectName(item.projectId)),
  recordId(item.id));

  const render = () => {
    const sentence = linkSentence(choice, record.headline, other?.headline ?? L('the other record', '상대 기록'));
    const list = queryText.trim() === '' ? recent : hits;
    return h('form', {
      class: 'dialog-body editor link-editor',
      onSubmit: (event) => {
        event.preventDefault();
        add();
      },
      onKeydown: (event) => {
        if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
          event.preventDefault();
          add();
        }
      },
    },
    h('header', { class: 'dialog-head' },
      h('div', null,
        h('h2', { class: 'dialog-title' }, L('Add a link', '연결 추가')),
        h('p', { class: 'dialog-sub' }, L('from ', ''), h('strong', null, `#${record.id} ${record.headline}`), L('', '에서'))),
      h('button', { class: 'icon-btn', type: 'button', title: L('Close', '닫기'), 'aria-label': L('Close', '닫기'), onClick: close }, icon('close'))),

    h('div', { class: 'editor-fields' },
      h('div', { class: 'field' },
        h('label', { class: 'field-label', for: 'link-search' }, L('1. The other record', '1. 연결할 기록')),
        other
          ? h('div', { class: 'picked' },
            stateGlyph(other.status === 'open' ? 'open' : other.status), kindIcon(other.kind),
            titleLine(other, { class: 'picked-title' }), recordId(other.id),
            button(L('Change', '바꾸기'), {
              small: true, onClick: () => {
                other = null;
                invalidateLayer();
              },
            }))
          : [
            h('div', { class: 'link-search' },
              h('label', { class: 'filter-field' },
                icon('search'),
                h('input', {
                  class: 'filter-input', id: 'link-search', type: 'search', value: queryText, autocomplete: 'off', 'data-autofocus': true,
                  placeholder: L('Search by title, tag or text', '제목, 태그, 내용으로 검색'),
                  onInput: (event) => {
                    queryText = event.target.value;
                    search();
                    invalidateLayer();
                  },
                })),
              h('label', { class: 'check' },
                h('input', {
                  type: 'checkbox', checked: everywhere,
                  onChange: (event) => {
                    everywhere = event.target.checked;
                    search();
                    invalidateLayer();
                  },
                }),
                h('span', null, L('All projects', '모든 프로젝트')))),
            h('div', { class: 'pick-list is-tall' },
              queryText.trim() === '' && list && list.length > 0 && h('p', { class: 'pick-heading' }, L('Recently changed in this project', '이 프로젝트에서 최근 바뀐 기록')),
              list == null
                ? h('p', { class: 'field-hint pick-note' }, searching ? L('Searching…', '검색 중…') : L('Type to find the record to link.', '연결할 기록을 검색하세요.'))
                : list.length === 0
                  ? h('p', { class: 'field-hint pick-note' }, L('No matching records.', '일치하는 기록이 없습니다.'))
                  : list.map(resultRow)),
          ]),

      h('div', { class: 'field' },
        h('span', { class: 'field-label', id: 'link-choice' }, L('2. How they connect, seen from this record', '2. 이 기록에서 본 관계')),
        h('div', { class: 'choice-grid', role: 'radiogroup', 'aria-labelledby': 'link-choice' }, CHOICES.map((key) => {
          const group = LINK_GROUPS.find((item) => item.key === key);
          return h('button', {
            class: cx('choice', choice === key && 'is-on', key === 'conflicts' && 'is-danger'), type: 'button', role: 'radio', key,
            'aria-checked': String(choice === key), title: `${linkPhrase(key)}: ${linkMeaning(key)}`,
            onClick: () => {
              choice = key;
              invalidateLayer();
            },
          }, relationGlyph(group.relation, group.side), h('span', { class: 'choice-name' }, linkPhrase(key)), h('span', { class: 'choice-hint' }, linkMeaning(key)));
        })),
        h('div', { class: 'choice-explain' },
          diagram(choice, record, other),
          h('p', { class: 'choice-sentence' }, sentence.map((piece) => (typeof piece === 'string'
            ? piece
            : h('strong', { class: piece.record === 'this' ? 'is-this' : 'is-other' }, piece.record === 'this' ? record.headline : (other?.headline ?? L('the other record', '상대 기록'))))))))),

      h('label', { class: 'field' },
        h('span', { class: 'field-label-row' },
          h('span', { class: 'field-label' }, L('3. Why (optional)', '3. 이유 (선택)')),
          codePoints(note) > NOTE_LIMIT - 40 && h('span', { class: cx('counter', codePoints(note.trim()) > NOTE_LIMIT && 'is-error') }, `${codePoints(note.trim())} / ${NOTE_LIMIT}`)),
        h('input', {
          class: 'input', type: 'text', value: note, autocomplete: 'off', placeholder: L('A short reason, shown next to the link', '연결 옆에 보일 짧은 이유'),
          onInput: (event) => {
            note = event.target.value;
            invalidateLayer();
          },
        })),

    h('div', { class: 'dialog-foot' },
      failure && h('p', { class: 'form-error', role: 'alert' }, icon('warning', { size: 14 }), h('span', null, failure)),
      h('div', { class: 'dialog-actions' },
        button(L('Cancel', '취소'), { onClick: close }),
        button(L('Add link', '연결 추가'), { kind: 'primary', type: 'submit', disabled: !canAdd(), busy: saving }))));
  };

  id = openDialog({ render, label: L('Add a link', '연결 추가'), size: 'wide' });
}
