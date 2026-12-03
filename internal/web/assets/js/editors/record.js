// The record editor: creates a record or changes one. While a title is typed it shows
// existing records that look alike, so a duplicate is noticed before it is saved, and it
// nudges toward a short title, because titles are what lists and the graph show.

import { h, cx } from '../dom.js';
import { icon } from '../icons.js';
import { L } from '../i18n.js';
import { api, url } from '../api.js';
import { codePoints, count } from '../format.js';
import { peek, refresh } from '../state.js';
import { invalidateLayer } from '../render.js';
import { currentRoute, formatRoute, VIEWS } from '../router.js';
import { KINDS, STATUSES } from '../model.js';
import { renderMarkdown } from '../markdown.js';
import { closeDialog, confirmDialog, openDialog, toast } from '../layer.js';
import { button, kindIcon, kindName, recordId, stateGlyph, stateName, titleLine } from '../components.js';
import { openRecord } from '../actions.js';
import { newProject } from './project.js';

const LIMITS = { title: 240, shortTitle: 60, body: 100_000, tagCount: 20, tagLength: 60, paths: 50, pathLength: 300 };

function splitTags(text) {
  return text.split(/[,\uff0c\n]/).map((tag) => tag.trim()).filter(Boolean);
}

function uniqueTags(tags) {
  const seen = new Set();
  return tags.filter((tag) => {
    const key = tag.toLowerCase();
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

function sameList(a, b) {
  return a.length === b.length && a.every((item, index) => item === b[index]);
}

/** Opens the editor for a new record. `projectId` preselects the project. */
export function newRecord({ projectId = null } = {}) {
  const projects = (peek('/api/now')?.projects ?? []).map((item) => item.project);
  if (projects.length === 0) {
    // Nowhere to put a record yet.
    newProject();
    return;
  }
  const route = currentRoute();
  const preferred = projectId ?? (VIEWS.includes(route.view) ? route.project : null);
  const start = projects.find((project) => project.id === preferred) ?? projects[0];
  open({ editing: null, projects, projectId: start.id });
}

/** Opens the editor for an existing record (with its text and revision). */
export function editRecord(record) {
  open({ editing: record, projects: [], projectId: record.projectId });
}

function open({ editing, projects, projectId }) {
  const creating = editing == null;
  const form = {
    projectId,
    kind: editing?.kind ?? 'task',
    status: editing?.status ?? 'open',
    title: editing?.title ?? '',
    body: editing?.body ?? '',
    tags: [...(editing?.tags ?? [])],
    tagText: '',
    pathsText: (editing?.paths ?? []).join('\n'),
    parent: null,
  };
  let baseRev = editing?.rev ?? 0;
  let preview = false;
  let saving = false;
  let failure = '';
  let similar = [];
  let similarTimer = null;
  let similarFor = '';
  let parentQuery = '';
  let parentHits = null;
  let parentTimer = null;

  const title = () => form.title.trim();
  const allTags = () => uniqueTags([...form.tags, ...splitTags(form.tagText)]);
  const paths = () => form.pathsText.split('\n').map((line) => line.trim()).filter(Boolean);

  const problems = () => {
    const found = {};
    if (codePoints(title()) > LIMITS.title) found.title = L(`The title is limited to ${LIMITS.title} characters.`, `제목은 ${LIMITS.title}자까지 쓸 수 있습니다.`);
    if (codePoints(form.body) > LIMITS.body) found.body = L(`The text is limited to ${count(LIMITS.body)} characters.`, `본문은 ${count(LIMITS.body)}자까지 쓸 수 있습니다.`);
    const tags = allTags();
    if (tags.length > LIMITS.tagCount) found.tags = L(`At most ${LIMITS.tagCount} tags.`, `태그는 ${LIMITS.tagCount}개까지 붙일 수 있습니다.`);
    else if (tags.some((tag) => codePoints(tag) > LIMITS.tagLength)) found.tags = L(`A tag is limited to ${LIMITS.tagLength} characters.`, `태그는 ${LIMITS.tagLength}자까지 쓸 수 있습니다.`);
    else if (tags.some((tag) => /["\\]/.test(tag))) found.tags = L('A tag cannot contain a quote or a backslash.', '태그에는 따옴표나 백슬래시를 쓸 수 없습니다.');
    const list = paths();
    if (list.length > LIMITS.paths) found.paths = L(`At most ${LIMITS.paths} paths.`, `경로는 ${LIMITS.paths}개까지 적을 수 있습니다.`);
    else if (list.some((path) => codePoints(path) > LIMITS.pathLength)) found.paths = L(`A path is limited to ${LIMITS.pathLength} characters.`, `경로 하나는 ${LIMITS.pathLength}자까지 쓸 수 있습니다.`);
    return found;
  };

  const patch = () => {
    const changes = {};
    if (title() !== editing.title) changes.title = title();
    if (form.body !== editing.body) changes.body = form.body;
    if (form.kind !== editing.kind) changes.kind = form.kind;
    if (form.status !== editing.status) changes.status = form.status;
    if (!sameList(allTags(), editing.tags)) changes.tags = allTags();
    if (!sameList(paths(), editing.paths)) changes.paths = paths();
    return changes;
  };

  const hasChanges = () => (creating
    ? title() !== '' || form.body !== '' || allTags().length > 0 || paths().length > 0
    : Object.keys(patch()).length > 0);
  const canSave = () => title() !== '' && Object.keys(problems()).length === 0 && hasChanges() && !saving;

  const findSimilar = () => {
    if (!creating) return;
    clearTimeout(similarTimer);
    const wanted = `${form.projectId}|${title()}|${allTags().join(',')}`;
    if (codePoints(title()) < 2) {
      similar = [];
      similarFor = '';
      return;
    }
    if (wanted === similarFor) return;
    similarTimer = setTimeout(async () => {
      try {
        const found = await api.get(url('/api/similar', { title: title(), tags: allTags(), project: form.projectId }));
        if (wanted !== `${form.projectId}|${title()}|${allTags().join(',')}`) return;
        similar = found;
        similarFor = wanted;
        invalidateLayer();
      } catch {
        // A hint only: without it the record can still be saved.
      }
    }, 400);
  };

  const findParents = () => {
    clearTimeout(parentTimer);
    const text = parentQuery.trim();
    if (text === '') {
      parentHits = null;
      return;
    }
    parentTimer = setTimeout(async () => {
      try {
        const hits = await api.get(url('/api/search', { q: text, project: form.projectId, limit: 6 }));
        if (text !== parentQuery.trim()) return;
        parentHits = hits.map((hit) => hit.record);
      } catch {
        parentHits = [];
      }
      invalidateLayer();
    }, 220);
  };

  const commitTags = (keepLast = false) => {
    let text = form.tagText;
    let rest = '';
    if (keepLast) {
      const at = Math.max(text.lastIndexOf(','), text.lastIndexOf('\uff0c'));
      if (at >= 0) {
        rest = text.slice(at + 1);
        text = text.slice(0, at + 1);
      }
    }
    form.tags = uniqueTags([...form.tags, ...splitTags(text)]);
    form.tagText = rest;
  };

  let id = 0;
  const close = () => closeDialog(id);
  const askClose = () => {
    if (!hasChanges() || saving) {
      close();
      return;
    }
    confirmDialog({
      title: L('Discard your changes?', '변경 사항을 버릴까요?'),
      message: creating ? L('The record has not been saved.', '이 기록은 아직 저장되지 않았습니다.') : L('What you changed in this record will be lost.', '이 기록에서 바꾼 내용이 사라집니다.'),
      confirm: L('Discard', '버리기'),
      danger: true,
      onConfirm: () => close(),
    });
  };

  const save = async () => {
    if (!canSave()) return;
    commitTags();
    saving = true;
    failure = '';
    invalidateLayer();
    try {
      if (creating) {
        const result = await api.post('/api/records', {
          projectId: form.projectId, kind: form.kind, title: title(), body: form.body, tags: allTags(), paths: paths(), status: form.status,
          parent: form.parent?.id ?? undefined,
        });
        refresh();
        close();
        openRecord(result.record);
        if (result.deduplicated) {
          toast(L(`An identical record was saved a moment ago. Opened #${result.record.id} instead of storing it twice.`,
            `방금 같은 기록이 저장되어 있었습니다. 두 번 저장하지 않고 기존 기록 #${result.record.id}번을 열었습니다.`), 'info');
        } else {
          toast(L(`Saved #${result.record.id}.`, `#${result.record.id} 저장됨.`), 'ok');
        }
      } else {
        const result = await api.patch(`/api/records/${editing.id}`, { ...patch(), expectedRev: baseRev });
        refresh();
        close();
        if (result.changed) toast(L(`Saved #${editing.id}.`, `#${editing.id} 저장됨.`), 'ok');
      }
    } catch (error) {
      saving = false;
      failure = error.message;
      if (!creating && error.kind === 'conflict') {
        // The record moved on while this was open. Fetch its revision, so saving again
        // applies only what was changed here on top of the newest version.
        try {
          const latest = await api.get(`/api/records/${editing.id}`);
          baseRev = latest.record.rev;
          failure = L('This record changed while you were editing. Save again to apply only your changes on top of the newest version.',
            '편집하는 동안 이 기록이 바뀌었습니다. 다시 저장하면 바꾼 항목만 최신 버전에 적용합니다.');
        } catch {
          // Keep the server's own words.
        }
      }
      invalidateLayer();
    }
  };

  const titleHint = () => {
    const length = codePoints(title());
    const found = problems().title;
    if (found) return h('span', { class: 'field-hint is-error' }, found);
    if (length === 0) {
      return h('span', { class: 'field-hint' }, L('Short and specific. It is what lists and the graph show; details go in the text.', '짧고 구체적으로. 목록과 그래프에 보이는 것이 제목입니다. 자세한 내용은 본문에 쓰세요.'));
    }
    if (length <= LIMITS.shortTitle) {
      return h('span', { class: 'field-hint' }, L('Reads at a glance.', '한눈에 읽힙니다.'));
    }
    return h('span', { class: 'field-hint is-warn' }, L(`Long: titles up to about ${LIMITS.shortTitle} characters are read at a glance. Consider moving the detail into the text.`,
      `깁니다. 제목은 ${LIMITS.shortTitle}자 안팎이어야 한눈에 읽힙니다. 자세한 내용은 본문으로 옮겨 보세요.`));
  };

  const render = () => {
    const found = problems();
    const length = codePoints(title());
    const projectName = projects.find((project) => project.id === form.projectId)?.name;
    return h('form', {
      class: 'dialog-body editor',
      onSubmit: (event) => {
        event.preventDefault();
        save();
      },
      onKeydown: (event) => {
        if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
          event.preventDefault();
          save();
        }
      },
    },
    h('header', { class: 'dialog-head' },
      h('div', null,
        h('h2', { class: 'dialog-title' }, creating ? L('New record', '새 기록') : L('Edit record', '기록 편집')),
        !creating && h('p', { class: 'dialog-sub' }, `#${editing.id}`)),
      h('button', { class: 'icon-btn', type: 'button', title: L('Close', '닫기'), 'aria-label': L('Close', '닫기'), onClick: askClose }, icon('close'))),

    h('div', { class: 'editor-fields' },
      creating && projects.length > 1 && h('label', { class: 'field field-inline' },
        h('span', { class: 'field-label' }, L('Project', '프로젝트')),
        h('select', {
          class: 'select', value: String(form.projectId),
          onChange: (event) => {
            form.projectId = Number(event.target.value);
            form.parent = null;
            parentHits = null;
            findSimilar();
            invalidateLayer();
          },
        }, projects.map((project) => h('option', { value: String(project.id), key: project.id }, project.name)))),
      creating && projects.length === 1 && h('div', { class: 'field field-inline' },
        h('span', { class: 'field-label' }, L('Project', '프로젝트')),
        h('span', { class: 'field-static' }, icon('folder', { size: 14 }), projectName)),

      h('div', { class: 'field field-inline' },
        h('span', { class: 'field-label', id: 'editor-kind' }, L('Kind', '종류')),
        h('div', { class: 'segmented', role: 'radiogroup', 'aria-labelledby': 'editor-kind' }, KINDS.map((kind) => h('button', {
          class: cx('segment', form.kind === kind && 'is-on'), type: 'button', role: 'radio', 'aria-checked': String(form.kind === kind), key: kind,
          onClick: () => {
            form.kind = kind;
            invalidateLayer();
          },
        }, kindIcon(kind), kindName(kind))))),

      h('label', { class: 'field' },
        h('span', { class: 'field-label-row' },
          h('span', { class: 'field-label' }, L('Title', '제목')),
          h('span', { class: cx('counter', length > LIMITS.shortTitle && 'is-warn', length > LIMITS.title && 'is-error') },
            length > LIMITS.shortTitle ? `${length} / ${LIMITS.title}` : `${length} / ${LIMITS.shortTitle}`)),
        h('input', {
          class: cx('input input-title', found.title && 'is-invalid'), type: 'text', value: form.title, autocomplete: 'off', 'data-autofocus': true,
          placeholder: L('What is this record about?', '무엇에 관한 기록인가요?'), 'aria-invalid': found.title ? 'true' : null,
          onInput: (event) => {
            form.title = event.target.value;
            findSimilar();
            invalidateLayer();
          },
        }),
        h('span', { class: 'title-meter', 'aria-hidden': 'true' },
          h('span', { class: cx('title-meter-fill', length > LIMITS.shortTitle && 'is-warn', length > LIMITS.title && 'is-error'), style: { width: `${Math.min(100, (length / LIMITS.shortTitle) * 100)}%` } })),
        titleHint()),

      creating && similar.length > 0 && h('div', { class: 'similar', role: 'status' },
        h('div', { class: 'similar-head' }, icon('info', { size: 14 }), L('Records like this already exist', '비슷한 기록이 이미 있습니다')),
        similar.slice(0, 4).map((match) => {
          const same = match.score >= 0.85;
          return h('a', {
            class: 'similar-row', key: `s${match.record.id}`, target: '_blank', rel: 'noopener',
            href: formatRoute({ view: 'now', project: match.record.projectId, record: match.record.id }),
            title: L('Open in a new tab, so what you typed stays here', '입력한 내용이 남도록 새 탭에서 열기'),
          },
          kindIcon(match.record.kind),
          titleLine(match.record, { class: 'similar-title' }),
          recordId(match.record.id),
          same && h('span', { class: 'similar-same' }, L('probably the same', '같은 기록일 수 있음')),
          h('span', { class: 'similar-score' }, `${Math.round(match.score * 100)}%`),
          icon('external', { size: 12 }));
        }),
        h('p', { class: 'field-hint' }, L('A hint only. Open one to check, or save anyway.', '참고용입니다. 열어서 확인하거나 그대로 저장해도 됩니다.'))),

      h('div', { class: 'field field-inline' },
        h('span', { class: 'field-label', id: 'editor-status' }, L('Status', '상태')),
        h('div', { class: 'segmented', role: 'radiogroup', 'aria-labelledby': 'editor-status' }, STATUSES.map((status) => h('button', {
          class: cx('segment', form.status === status && 'is-on'), type: 'button', role: 'radio', 'aria-checked': String(form.status === status), key: status,
          title: status === 'doing' ? L('In progress claims the record for you.', '진행 중으로 두면 이 기록을 내가 맡게 됩니다.') : null,
          onClick: () => {
            form.status = status;
            invalidateLayer();
          },
        }, stateGlyph(status, { label: false }), stateName(status))))),

      h('div', { class: 'field' },
        h('span', { class: 'field-label-row' },
          h('label', { class: 'field-label', for: 'editor-body' }, L('Text', '본문')),
          h('span', { class: 'segmented mini', role: 'tablist' },
            h('button', { class: cx('segment', !preview && 'is-on'), type: 'button', role: 'tab', 'aria-selected': String(!preview), onClick: () => { preview = false; invalidateLayer(); } }, L('Write', '쓰기')),
            h('button', { class: cx('segment', preview && 'is-on'), type: 'button', role: 'tab', 'aria-selected': String(preview), onClick: () => { preview = true; invalidateLayer(); } }, L('Preview', '미리보기')))),
        preview
          ? h('div', { class: 'editor-preview', key: 'preview' }, form.body.trim() === ''
            ? h('p', { class: 'field-hint' }, L('Nothing to preview.', '미리 볼 내용이 없습니다.'))
            : h('div', { static: `md:${form.body}` }, renderMarkdown(form.body)))
          : h('textarea', {
            class: cx('textarea editor-body', found.body && 'is-invalid'), id: 'editor-body', key: 'write', rows: 9, value: form.body,
            placeholder: L('The reason for a decision, what was found, what "done" means…', '결정의 이유, 알아낸 것, 완료 조건…'),
            onInput: (event) => {
              form.body = event.target.value;
              invalidateLayer();
            },
          }),
        found.body
          ? h('span', { class: 'field-hint is-error' }, found.body)
          : h('span', { class: 'field-hint' }, L('Markdown works: headings, lists, - [ ] tasks, tables, code.', '마크다운을 쓸 수 있습니다: 제목, 목록, - [ ] 할 일, 표, 코드.'))),

      h('div', { class: 'field' },
        h('label', { class: 'field-label', for: 'editor-tags' }, L('Tags', '태그')),
        h('div', { class: cx('tag-field', found.tags && 'is-invalid'), onClick: (event) => event.currentTarget.querySelector('input')?.focus() },
          form.tags.map((tag) => h('span', { class: 'tag tag-editable', key: tag }, tag,
            h('button', {
              type: 'button', class: 'tag-remove', title: L(`Remove ${tag}`, `${tag} 삭제`), 'aria-label': L(`Remove tag ${tag}`, `태그 ${tag} 삭제`),
              onClick: (event) => {
                event.stopPropagation();
                form.tags = form.tags.filter((item) => item !== tag);
                findSimilar();
                invalidateLayer();
              },
            }, icon('close', { size: 10 })))),
          h('input', {
            class: 'tag-input', id: 'editor-tags', type: 'text', value: form.tagText, autocomplete: 'off',
            placeholder: form.tags.length === 0 ? L('Add a tag', '태그 추가') : '',
            onInput: (event) => {
              form.tagText = event.target.value;
              if (/[,\uff0c]/.test(form.tagText)) commitTags(true);
              findSimilar();
              invalidateLayer();
            },
            onKeydown: (event) => {
              if (event.key === 'Enter' && !event.metaKey && !event.ctrlKey) {
                event.preventDefault();
                commitTags();
                invalidateLayer();
              } else if (event.key === 'Backspace' && form.tagText === '' && form.tags.length > 0) {
                form.tags = form.tags.slice(0, -1);
                invalidateLayer();
              }
            },
            onBlur: () => {
              commitTags();
              invalidateLayer();
            },
          })),
        h('span', { class: cx('field-hint', found.tags && 'is-error') }, found.tags ?? L('Separate with a comma or Enter.', '쉼표나 Enter로 구분합니다.'))),

      h('label', { class: 'field' },
        h('span', { class: 'field-label' }, L('Files', '파일')),
        h('textarea', {
          class: cx('textarea mono', found.paths && 'is-invalid'), rows: 2, value: form.pathsText, spellcheck: 'false',
          placeholder: 'src/checkout\nsrc/cart/total.ts',
          onInput: (event) => {
            form.pathsText = event.target.value;
            invalidateLayer();
          },
        }),
        h('span', { class: cx('field-hint', found.paths && 'is-error') }, found.paths ?? L('One per line: the files or folders this work touches. Troy warns when two agents\' work overlaps.',
          '한 줄에 하나씩. 이 작업이 건드리는 파일이나 폴더입니다. 두 에이전트의 작업이 겹치면 Troy가 알려 줍니다.'))),

      creating && h('div', { class: 'field' },
        h('label', { class: 'field-label', for: 'editor-parent' }, L('Part of', '상위 작업')),
        form.parent
          ? h('div', { class: 'picked' }, kindIcon(form.parent.kind), titleLine(form.parent, { class: 'picked-title' }), recordId(form.parent.id),
            h('button', {
              class: 'icon-btn small', type: 'button', title: L('Clear', '지우기'), 'aria-label': L('Clear the parent', '상위 작업 지우기'),
              onClick: () => {
                form.parent = null;
                invalidateLayer();
              },
            }, icon('close', { size: 14 })))
          : [
            h('input', {
              class: 'input', id: 'editor-parent', type: 'search', value: parentQuery, autocomplete: 'off',
              placeholder: L('Search for the record this is a part of (optional)', '이 기록이 속한 상위 기록 검색 (선택)'),
              onInput: (event) => {
                parentQuery = event.target.value;
                findParents();
                invalidateLayer();
              },
            }),
            parentHits != null && h('div', { class: 'pick-list' }, parentHits.length === 0
              ? h('p', { class: 'field-hint' }, L('No matching records.', '일치하는 기록이 없습니다.'))
              : parentHits.map((record) => h('button', {
                class: 'pick-row', type: 'button', key: `p${record.id}`,
                onClick: () => {
                  form.parent = record;
                  parentQuery = '';
                  parentHits = null;
                  invalidateLayer();
                },
              }, kindIcon(record.kind), titleLine(record, { class: 'pick-title' }), recordId(record.id)))),
          ])),

    // What went wrong stays with the buttons, in view however far the form is scrolled.
    h('div', { class: 'dialog-foot' },
      failure && h('p', { class: 'form-error', role: 'alert' }, icon('warning', { size: 14 }), h('span', null, failure)),
      h('div', { class: 'dialog-actions' },
        h('span', { class: 'dialog-actions-note' }, creating
          ? L('Saved by "app": agents see it at once.', '"app" 이름으로 저장되며 에이전트가 바로 볼 수 있습니다.') : null),
        button(L('Cancel', '취소'), { onClick: askClose }),
        button(creating ? L('Create', '만들기') : L('Save', '저장'), { kind: 'primary', type: 'submit', disabled: !canSave(), busy: saving }))));
  };

  id = openDialog({ render, label: creating ? L('New record', '새 기록') : L('Edit record', '기록 편집'), size: 'large', onRequestClose: askClose });
}
