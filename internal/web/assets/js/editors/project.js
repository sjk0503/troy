// Projects: create one, change its name, summary and linked folders, archive it, delete it.

import { h, cx } from '../dom.js';
import { icon } from '../icons.js';
import { L } from '../i18n.js';
import { api } from '../api.js';
import { codePoints, count, homeRelative } from '../format.js';
import { refresh } from '../state.js';
import { invalidateLayer } from '../render.js';
import { currentRoute, navigate } from '../router.js';
import { closeDialog, confirmDialog, openDialog, toast } from '../layer.js';
import { button, counted } from '../components.js';
import { reportError, whileLeaving } from '../actions.js';

const LIMITS = { name: 120, summary: 5000, paths: 20 };

export function newProject() {
  open(null);
}

export function editProject(project) {
  open(project);
}

/** Archives or restores a project. Nothing is deleted either way. */
export async function archiveProject(project, archived) {
  try {
    await api.patch(`/api/projects/${project.id}`, { status: archived ? 'archived' : 'active' });
    refresh();
    toast(archived
      ? L(`Archived "${project.name}". It is under "Archived" in the sidebar.`, `"${project.name}" 프로젝트를 보관했습니다. 사이드바의 "보관된 프로젝트"에 있습니다.`)
      : L(`Restored "${project.name}".`, `"${project.name}" 프로젝트를 되돌렸습니다.`), 'ok');
  } catch (error) {
    reportError(error);
  }
}

/** Asks before deleting a project: its name has to be typed. `summary` is a ProjectSummary. */
export function askDeleteProject(summary, afterwards = () => {}) {
  const { project, stats } = summary;
  confirmDialog({
    title: L(`Delete "${project.name}"?`, `"${project.name}" 프로젝트를 삭제할까요?`),
    message: L(`The project and its ${counted(stats.records, 'record', '기록')} are permanently deleted, with their links and history. This cannot be undone. To keep the data and only hide the project, archive it instead.`,
      `프로젝트와 ${counted(stats.records, 'record', '기록')}가 연결과 변경 이력까지 모두 영구 삭제됩니다. 되돌릴 수 없습니다. 데이터는 두고 숨기기만 하려면 보관하세요.`),
    confirm: L('Delete project', '프로젝트 삭제'),
    danger: true,
    typed: project.name,
    onConfirm: async () => {
      await whileLeaving('project', project.id, () => api.delete(`/api/projects/${project.id}`), () => {
        const route = currentRoute();
        if (route.project === project.id) navigate({ view: 'now', project: null, record: null }, { replace: true });
      });
      refresh();
      toast(L(`Deleted "${project.name}".`, `"${project.name}" 프로젝트를 삭제했습니다.`), 'ok');
      afterwards();
    },
  });
}

function open(editing) {
  const creating = editing == null;
  const form = {
    name: editing?.name ?? '',
    summary: editing?.summary ?? '',
    paths: [...(editing?.paths ?? [])],
    pathText: '',
    archived: editing?.status === 'archived',
  };
  let saving = false;
  let failure = '';
  let stats = null;
  if (!creating) {
    // The record count, for the delete confirmation.
    api.get('/api/projects?archived=1').then((all) => {
      stats = all.find((item) => item.project.id === editing.id)?.stats ?? null;
      invalidateLayer();
    }, () => {});
  }

  const name = () => form.name.trim();
  const summary = () => form.summary.trim();
  const problems = () => {
    const found = {};
    if (codePoints(name()) > LIMITS.name) found.name = L(`The name is limited to ${LIMITS.name} characters.`, `이름은 ${LIMITS.name}자까지 쓸 수 있습니다.`);
    if (codePoints(summary()) > LIMITS.summary) found.summary = L(`The summary is limited to ${count(LIMITS.summary)} characters.`, `요약은 ${count(LIMITS.summary)}자까지 쓸 수 있습니다.`);
    if (form.paths.length > LIMITS.paths) found.paths = L(`At most ${LIMITS.paths} folders.`, `폴더는 ${LIMITS.paths}개까지 연결할 수 있습니다.`);
    return found;
  };
  const samePaths = () => form.paths.length === (editing?.paths ?? []).length && form.paths.every((path) => editing.paths.includes(path));
  const hasChanges = () => (creating
    ? name() !== '' || summary() !== '' || form.paths.length > 0 || form.pathText.trim() !== ''
    : name() !== editing.name || summary() !== editing.summary || !samePaths() || form.archived !== (editing.status === 'archived') || form.pathText.trim() !== '');
  const canSave = () => name() !== '' && Object.keys(problems()).length === 0 && (creating || hasChanges()) && !saving;

  const addPath = () => {
    const text = form.pathText.trim();
    if (text === '') return;
    for (const line of text.split('\n').map((item) => item.trim()).filter(Boolean)) {
      if (!form.paths.includes(line)) form.paths.push(line);
    }
    form.pathText = '';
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
      message: L('What you typed here will be lost.', '여기에 입력한 내용이 사라집니다.'),
      confirm: L('Discard', '버리기'),
      danger: true,
      onConfirm: () => close(),
    });
  };

  const save = async () => {
    addPath();
    if (!canSave()) {
      invalidateLayer();
      return;
    }
    saving = true;
    failure = '';
    invalidateLayer();
    try {
      if (creating) {
        const project = await api.post('/api/projects', { name: name(), summary: summary(), paths: form.paths });
        refresh();
        close();
        navigate({ view: 'now', project: project.id, record: null });
        toast(L(`Created "${project.name}".`, `"${project.name}" 프로젝트를 만들었습니다.`), 'ok');
      } else {
        const changes = {};
        if (name() !== editing.name) changes.name = name();
        if (summary() !== editing.summary) changes.summary = summary();
        if (form.archived !== (editing.status === 'archived')) changes.status = form.archived ? 'archived' : 'active';
        if (!samePaths()) {
          // Apply what was added and removed here to the list as it is stored now, so a
          // folder an agent linked while this dialog was open is not dropped.
          let stored = editing.paths;
          try {
            const all = await api.get('/api/projects?archived=1');
            stored = all.find((item) => item.project.id === editing.id)?.project.paths ?? editing.paths;
          } catch {
            stored = editing.paths;
          }
          const removed = editing.paths.filter((path) => !form.paths.includes(path));
          const added = form.paths.filter((path) => !editing.paths.includes(path));
          changes.paths = [...stored.filter((path) => !removed.includes(path)), ...added.filter((path) => !stored.includes(path))];
        }
        await api.patch(`/api/projects/${editing.id}`, changes);
        refresh();
        close();
        toast(L('Project saved.', '프로젝트를 저장했습니다.'), 'ok');
      }
    } catch (error) {
      saving = false;
      failure = error.message;
      invalidateLayer();
    }
  };

  const render = () => {
    const found = problems();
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
        h('h2', { class: 'dialog-title' }, creating ? L('New project', '새 프로젝트') : L('Edit project', '프로젝트 편집')),
        creating && h('p', { class: 'dialog-sub' }, L('An agent also creates a project by itself, with its first save in a repository.', '에이전트도 저장소에서 처음 저장할 때 프로젝트를 스스로 만듭니다.'))),
      h('button', { class: 'icon-btn', type: 'button', title: L('Close', '닫기'), 'aria-label': L('Close', '닫기'), onClick: askClose }, icon('close'))),

    h('div', { class: 'editor-fields' },
      h('label', { class: 'field' },
        h('span', { class: 'field-label' }, L('Name', '이름')),
        h('input', {
          class: cx('input', found.name && 'is-invalid'), type: 'text', value: form.name, autocomplete: 'off', 'data-autofocus': true,
          placeholder: L('Project name', '프로젝트 이름'),
          onInput: (event) => {
            form.name = event.target.value;
            invalidateLayer();
          },
        }),
        found.name && h('span', { class: 'field-hint is-error' }, found.name)),

      h('label', { class: 'field' },
        h('span', { class: 'field-label' }, L('Summary', '요약')),
        h('textarea', {
          class: cx('textarea', found.summary && 'is-invalid'), rows: 3, value: form.summary,
          onInput: (event) => {
            form.summary = event.target.value;
            invalidateLayer();
          },
        }),
        h('span', { class: cx('field-hint', found.summary && 'is-error') }, found.summary ?? L('What the project is, in a sentence or two. Agents read this at the start of every session.', '프로젝트가 무엇인지 한두 문장으로. 에이전트가 세션을 시작할 때마다 읽습니다.'))),

      h('div', { class: 'field' },
        h('label', { class: 'field-label', for: 'project-path' }, L('Linked folders', '연결된 폴더')),
        form.paths.length > 0 && h('ul', { class: 'folder-list' }, form.paths.map((path) => h('li', { class: 'folder-row', key: path },
          icon('folder', { size: 14 }),
          h('code', { class: 'path', title: path }, homeRelative(path)),
          h('button', {
            class: 'icon-btn small', type: 'button', title: L('Unlink this folder', '이 폴더 연결 해제'), 'aria-label': L(`Unlink ${path}`, `${path} 연결 해제`),
            onClick: () => {
              form.paths = form.paths.filter((item) => item !== path);
              invalidateLayer();
            },
          }, icon('close', { size: 14 }))))),
        h('div', { class: 'folder-add' },
          h('input', {
            class: 'input mono-input', id: 'project-path', type: 'text', value: form.pathText, autocomplete: 'off', spellcheck: 'false',
            placeholder: L('Full path, for example /Users/me/dev/shop', '전체 경로, 예: /Users/me/dev/shop'),
            onInput: (event) => {
              form.pathText = event.target.value;
              invalidateLayer();
            },
            onKeydown: (event) => {
              if (event.key === 'Enter' && !event.metaKey && !event.ctrlKey) {
                event.preventDefault();
                addPath();
                invalidateLayer();
              }
            },
          }),
          button(L('Add', '추가'), {
            disabled: form.pathText.trim() === '', onClick: () => {
              addPath();
              invalidateLayer();
            },
          })),
        h('span', { class: cx('field-hint', found.paths && 'is-error') }, found.paths ?? L('Agents working inside these folders are matched to this project. Usually this is the repository\'s folder.',
          '이 폴더 안에서 일하는 에이전트는 이 프로젝트로 연결됩니다. 보통은 저장소 폴더입니다.'))),

      !creating && h('div', { class: 'field' },
        h('label', { class: 'check' },
          h('input', {
            type: 'checkbox', checked: form.archived,
            onChange: (event) => {
              form.archived = event.target.checked;
              invalidateLayer();
            },
          }),
          h('span', null, L('Archived', '보관됨'))),
        h('span', { class: 'field-hint' }, L('An archived project leaves the sidebar and the live strip. Nothing is deleted, and you can restore it any time.',
          '보관한 프로젝트는 사이드바와 진행 중 표시줄에서 빠집니다. 아무것도 삭제되지 않으며 언제든 되돌릴 수 있습니다.'))),

      !creating && h('div', { class: 'danger-zone' },
        h('div', null,
          h('strong', null, L('Delete this project', '이 프로젝트 삭제')),
          h('p', { class: 'field-hint' }, L('Its records and their links are deleted with it.', '기록과 연결도 함께 삭제됩니다.'))),
        button(L('Delete…', '삭제…'), {
          kind: 'danger', icon: 'trash',
          onClick: () => askDeleteProject({ project: editing, stats: stats ?? { records: 0 } }, () => close()),
        }))),

    h('div', { class: 'dialog-foot' },
      failure && h('p', { class: 'form-error', role: 'alert' }, icon('warning', { size: 14 }), h('span', null, failure)),
      h('div', { class: 'dialog-actions' },
        button(L('Cancel', '취소'), { onClick: askClose }),
        button(creating ? L('Create', '만들기') : L('Save', '저장'), { kind: 'primary', type: 'submit', disabled: !canSave(), busy: saving }))));
  };

  id = openDialog({ render, label: creating ? L('New project', '새 프로젝트') : L('Edit project', '프로젝트 편집'), size: 'medium', onRequestClose: askClose });
}
