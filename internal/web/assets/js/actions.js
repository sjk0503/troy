// What the person can do from more than one screen: go to a record, change a status,
// release a claim, copy something. Each write tells the server, shows the answer at once
// and then lets the refresh bring everything else up to date.

import { api } from './api.js';
import { copyText } from './dom.js';
import { L } from './i18n.js';
import { toast } from './layer.js';
import { invalidate } from './render.js';
import { currentRoute, formatRoute, navigate, viewRoute, VIEWS, withRoute } from './router.js';
import { peek, prime, refresh } from './state.js';

// MARK: Going places

/**
 * The route that opens `record` in the inspector, staying where the person is: the same
 * view, and the same scope unless the record lives in another project than the one shown.
 */
export function recordRoute(record, route = currentRoute()) {
  const inScope = VIEWS.includes(route.view);
  if (inScope && (route.project == null || route.project === record.projectId)) return withRoute(route, { record: record.id });
  return { ...viewRoute(route, inScope ? route.view : 'now', record.projectId), record: record.id };
}

/** The route that goes to the record's own project and opens it there. */
export function projectRecordRoute(record, route = currentRoute()) {
  const view = VIEWS.includes(route.view) ? route.view : 'now';
  if (route.view === view && route.project === record.projectId) return withRoute(route, { record: record.id });
  return { ...viewRoute(route, view, record.projectId), record: record.id };
}

export function recordHref(record, route) {
  return formatRoute(recordRoute(record, route));
}

export function openRecord(record, { replace = false } = {}) {
  navigate(recordRoute(record), { replace });
}

export function closeInspector() {
  const route = currentRoute();
  if (route.record != null) navigate(withRoute(route, { record: null }));
}

/** The address of a project in the view the person is in, or its Now view. */
export function projectHref(projectId, route = currentRoute()) {
  const view = VIEWS.includes(route.view) ? route.view : 'now';
  return formatRoute(viewRoute({ view: 'home', project: null, record: null }, view, projectId));
}

/** The records list of a scope with a filter applied. */
export function recordsHref(projectId, filter = {}) {
  return formatRoute({
    view: 'records', project: projectId, record: null, q: '', kinds: [], states: [], tag: '', superseded: false, sort: 'updated', ...filter,
  });
}

/** The graph centred on one record. */
export function graphHref(record) {
  return formatRoute({ view: 'graph', project: record.projectId, record: record.id, mode: 'focus', focus: record.id });
}

// MARK: Writing

function report(error) {
  toast(error?.message ?? String(error), 'error');
}

function showRecord(result) {
  // The reply carries the record as it is now: show it before the refresh arrives.
  const path = `/api/records/${result.record.id}`;
  const known = peek(path);
  if (known) prime(path, { ...known, record: result.record, advisories: result.advisories ?? known.advisories });
}

/**
 * Sets a record's status. A change made here is the person's decision, so it also takes
 * over or ends an agent's claim. Resolves to true when it worked.
 */
export async function setStatus(record, status) {
  if (record.status === status) return true;
  try {
    const result = await api.patch(`/api/records/${record.id}`, { status });
    showRecord(result);
    refresh();
    return true;
  } catch (error) {
    report(error);
    return false;
  }
}

/** Ends a claim: the record is open again and another agent can take it. */
export async function releaseClaim(record) {
  const ok = await setStatus(record, 'open');
  if (ok) toast(L(`Released #${record.id}. It is open again.`, `#${record.id}의 담당을 해제했습니다. 다시 열림 상태입니다.`), 'ok');
  return ok;
}

// What is being deleted right now. The event that announces a deletion can arrive before the
// answer to the request does; until the answer is in, the screens do not ask for it again.
const leaving = new Set();

/** True while the deletion of this record ('record', id) or project ('project', id) is under way. */
export function isLeaving(what, id) {
  return id != null && leaving.has(`${what}:${id}`);
}

/** Runs a deletion with the thing marked as leaving, and unmarks it once `after` has moved away. */
export async function whileLeaving(what, id, work, after = () => {}) {
  const key = `${what}:${id}`;
  leaving.add(key);
  try {
    await work();
    after();
  } finally {
    leaving.delete(key);
    // Refused by the server: the thing is still there and shows again.
    invalidate();
  }
}

export async function deleteRecord(record) {
  await whileLeaving('record', record.id, () => api.delete(`/api/records/${record.id}`), () => {
    const route = currentRoute();
    if (route.record === record.id) navigate(withRoute(route, { record: null }), { replace: true });
  });
  refresh();
  toast(L(`Deleted #${record.id}.`, `#${record.id} 기록을 삭제했습니다.`), 'ok');
}

export async function removeLink(link) {
  try {
    await api.delete(`/api/links/${link.id}`);
    refresh();
    return true;
  } catch (error) {
    report(error);
    return false;
  }
}

/** Copies text and says so. */
export async function copy(text, said = L('Copied', '복사했습니다')) {
  if (await copyText(text)) toast(said, 'ok');
  else toast(L('Copying did not work in this browser. Select the text and copy it by hand.', '이 브라우저에서는 복사하지 못했습니다. 텍스트를 선택해 직접 복사하세요.'), 'error');
}

/** Copies the session brief of a project: what an agent gets from troy_context. */
export async function copyBrief(projectId) {
  try {
    const brief = await api.get(`/api/projects/${projectId}/brief?sessionStart=0`);
    await copy(brief.text, L('Session brief copied. Paste it into a new AI session.', '인계 메모를 복사했습니다. 새 AI 세션에 붙여 넣으세요.'));
  } catch (error) {
    report(error);
  }
}

export { report as reportError };
