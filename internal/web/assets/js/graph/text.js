// Every sentence the graph shows, in English and Korean. `L` is the host's translator:
// L("English", "한국어") returns the one for the current language.

export function kindName(L, kind) {
  switch (kind) {
    case 'task':
      return L('Task', '할 일');
    case 'decision':
      return L('Decision', '결정');
    case 'note':
      return L('Note', '메모');
    case 'result':
      return L('Result', '결과');
    case 'prompt':
      return L('Prompt', '프롬프트');
    default:
      return String(kind);
  }
}

/** A status in one or two words, as the legend and the cards say it. */
export function stateName(L, state) {
  switch (state) {
    case 'doing':
      return L('In progress', '진행 중');
    case 'stopped':
      return L('Session ended', '세션 종료');
    case 'ready':
      return L('Can start now', '바로 시작 가능');
    case 'blocked':
      return L('Waiting', '대기');
    case 'done':
      return L('Done', '완료');
    case 'dropped':
      return L('Dropped', '중단');
    case 'superseded':
      return L('Replaced', '대체됨');
    default:
      return L('Open', '열림');
  }
}

/** "Waits on #6", or with more than one: "Waits on #6 +2". */
export function waitsOnText(L, ids) {
  const first = ids[0];
  const rest = ids.length - 1;
  if (rest <= 0) return L(`Waits on #${first}`, `#${first} 끝나야 시작`);
  return L(`Waits on #${first} +${rest}`, `#${first} 외 ${rest}건 끝나야 시작`);
}

/** How far a parent's parts are, as a sentence for a tooltip. */
export function progressText(L, progress) {
  return L(`${progress.done} of ${progress.total} done`, `${progress.total}개 중 ${progress.done}개 완료`);
}

/** The same with what is in progress now and what stopped when its session ended, each counted apart. */
export function progressDetail(L, progress) {
  const parts = [progressText(L, progress)];
  if (progress.doing > 0) parts.push(doingCountText(L, progress.doing));
  if (progress.stopped > 0) parts.push(stoppedCountText(L, progress.stopped));
  return parts.join(', ');
}

/** The same in the few characters a card has room for. */
export function progressShort(L, progress) {
  return L(`${progress.done}/${progress.total} done`, `${progress.done}/${progress.total} 완료`);
}

export function doingCountText(L, count) {
  return L(`${count} in progress`, `진행 중 ${count}`);
}

export function stoppedCountText(L, count) {
  return L(`${count} stopped (session ended)`, `세션 종료로 멈춤 ${count}`);
}

/** What "session ended" means, for a tooltip. */
export function stoppedHint(L) {
  return L('The session that claimed this has ended. Nobody is working on it now.', '이 기록을 맡은 세션이 끝났습니다. 지금은 아무도 작업하지 않습니다.');
}

export function staleText(L) {
  return L('stale', '멈춘 듯');
}

export function staleHint(L) {
  return L('Claimed more than 24 hours ago. It may have been abandoned.', '맡은 지 24시간이 넘었습니다. 멈춰 있을 수 있습니다.');
}

/** The status sentence of a record, for the tooltip and for screen readers. */
export function stateSentence(L, node, formatAge) {
  const record = node.record;
  switch (node.state) {
    case 'doing': {
      const who = record.assignee || L('someone', '누군가');
      const since = record.claimedAt != null ? formatAge(record.claimedAt) : '';
      const text = since ? L(`In progress by ${who}, ${since}`, `${who} 진행 중, ${since}`) : L(`In progress by ${who}`, `${who} 진행 중`);
      return record.stale ? `${text} (${staleText(L)})` : text;
    }
    case 'stopped': {
      const who = record.assignee || L('someone', '누군가');
      const since = record.claimedAt != null ? formatAge(record.claimedAt) : '';
      const claim = since ? L(`Claimed by ${who}, ${since}`, `${who} 담당, ${since}`) : L(`Claimed by ${who}`, `${who} 담당`);
      return `${stateName(L, 'stopped')}. ${claim}. ${stoppedHint(L)}`;
    }
    case 'blocked':
      return waitsOnText(L, node.waitsOn);
    default:
      return stateName(L, node.state);
  }
}

/**
 * How a neighbour relates to a record, seen from that record. `key` is a focus group.
 * `title` is the short caption, `hint` says the same in a plain sentence.
 */
export function groupText(L, key) {
  switch (key) {
    case 'needs':
      return { title: L('Needs first', '선행'), hint: L('must be finished before this', '먼저 끝나야 하는 일') };
    case 'unblocks':
      return { title: L('Unblocks', '후속'), hint: L('waits on this', '이 기록을 기다리는 일') };
    case 'cameFrom':
      return { title: L('Came from', '근거'), hint: L('what this is based on', '이 기록이 나온 바탕') };
    case 'ledTo':
      return { title: L('Led to', '파생'), hint: L('what came out of this', '여기서 나온 기록') };
    case 'replaces':
      return { title: L('Replaces', '이전 기록'), hint: L('the older record this took over from', '이 기록으로 대체된 옛 기록') };
    case 'replacedBy':
      return { title: L('Replaced by', '새 기록'), hint: L('the newer record that took over', '이 기록을 대체한 기록') };
    case 'partOf':
      return { title: L('Part of', '상위'), hint: L('the larger piece of work', '이 기록이 속한 일') };
    case 'contains':
      return { title: L('Contains', '하위'), hint: L('the parts of this', '이 기록에 속한 일') };
    case 'related':
      return { title: L('Related', '관련'), hint: L('same topic, no order', '같은 주제, 순서 없음') };
    default:
      return { title: L('Conflicts with', '충돌'), hint: L('contradicts this or overlaps it', '서로 어긋나거나 겹치는 기록') };
  }
}

/** The words on an edge of the project map, seen from the record at one of its ends. */
export function edgeText(L, edge, fromId) {
  if (edge.relation === 'collision') return L('same files', '같은 파일 작업 중');
  const seenFromStart = edge.from === fromId;
  switch (edge.relation) {
    case 'depends_on':
      return seenFromStart ? groupText(L, 'unblocks').title : groupText(L, 'needs').title;
    case 'derived_from':
      return seenFromStart ? groupText(L, 'ledTo').title : groupText(L, 'cameFrom').title;
    case 'supersedes':
      return seenFromStart ? groupText(L, 'replacedBy').title : groupText(L, 'replaces').title;
    case 'part_of':
      return seenFromStart ? groupText(L, 'contains').title : groupText(L, 'partOf').title;
    case 'relates_to':
      return groupText(L, 'related').title;
    default:
      return groupText(L, 'conflicts').title;
  }
}

/** The words on an edge that is looked at on its own: read along the arrow, from the earlier record. */
export function relationText(L, relation) {
  switch (relation) {
    case 'depends_on':
      return L('then', '그다음');
    case 'derived_from':
      return L('led to', '파생');
    case 'supersedes':
      return L('replaced by', '대체');
    case 'part_of':
      return L('contains', '하위');
    case 'relates_to':
      return L('related', '관련');
    case 'collision':
      return L('same files', '같은 파일 작업 중');
    default:
      return L('conflict', '충돌');
  }
}

/** The two ends of a relation as the legend names them, read in the direction it is drawn. */
export function legendRelation(L, relation) {
  switch (relation) {
    case 'depends_on':
      return { from: L('first', '선행'), to: L('then', '후속'), hint: L('The record on the right cannot be finished before the one on the left. Amber while it still waits.', '왼쪽 기록이 끝나야 오른쪽 기록을 끝낼 수 있습니다. 아직 기다리는 중이면 주황색입니다.') };
    case 'derived_from':
      return { from: L('source', '근거'), to: L('outcome', '파생'), hint: L('The record on the right was made from the one on the left, or justified by it.', '오른쪽 기록이 왼쪽 기록에서 나왔거나 그것을 근거로 합니다.') };
    case 'supersedes':
      return { from: L('old', '이전'), to: L('new', '대체'), hint: L('The record on the right replaces the one on the left.', '오른쪽 기록이 왼쪽 기록을 대체합니다.') };
    case 'part_of':
      return { from: '', to: L('part of', '상위와 하위'), hint: L('A parent heads its lane; a nested parent gets a box around its parts.', '상위 기록이 줄의 머리가 되고, 그 안의 상위 기록은 하위를 상자로 묶습니다.') };
    case 'relates_to':
      return { from: '', to: L('related', '관련'), hint: L('Same topic. No order, so no arrow.', '같은 주제입니다. 순서가 없어 화살표가 없습니다.') };
    default:
      return { from: '', to: L('conflict', '충돌'), hint: L('Contradicting decisions, or two agents working on the same files.', '서로 어긋나는 결정, 또는 두 에이전트가 같은 파일을 작업 중입니다.') };
  }
}

/** The rule of the map in one short sentence, and the same rule spelled out for a tooltip. */
export function flowRule(L) {
  return L('Work flows left to right.', '일은 왼쪽에서 오른쪽으로 흐릅니다.');
}

export function flowRuleHint(L) {
  return L('An arrow points from what comes first to what comes after it. Lines without an arrowhead say nothing about order.', '화살표는 먼저 할 일에서 그다음 일을 가리킵니다. 화살표 없는 선은 순서와 관계없습니다.');
}
