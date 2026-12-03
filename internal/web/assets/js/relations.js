// The words for links. A link is always described from the record being looked at, in
// plain phrases: "needs first", "unblocks", "came from", and so on.

import { L, particle } from './i18n.js';

/**
 * The name of a link group (see LINK_GROUPS in model.js). The graph module uses the same
 * words in its focus view and its legend, so a link reads the same wherever it is shown.
 */
export function linkPhrase(key) {
  switch (key) {
    case 'conflicts': return L('Conflicts with', '충돌');
    case 'needs': return L('Needs first', '선행');
    case 'unblocks': return L('Unblocks', '후속');
    case 'partOf': return L('Part of', '상위');
    case 'contains': return L('Contains', '하위');
    case 'cameFrom': return L('Came from', '근거');
    case 'ledTo': return L('Led to', '파생');
    case 'replaces': return L('Replaces', '이전 기록');
    case 'replacedBy': return L('Replaced by', '새 기록');
    default: return L('Related', '관련');
  }
}

/** A few words saying what the records in a link group are to this one. */
export function linkMeaning(key) {
  switch (key) {
    case 'conflicts': return L('contradicts this or overlaps it', '서로 어긋나거나 겹치는 기록');
    case 'needs': return L('must be finished before this', '먼저 끝나야 하는 일');
    case 'unblocks': return L('waits on this', '이 기록을 기다리는 일');
    case 'partOf': return L('the larger piece of work', '이 기록이 속한 일');
    case 'contains': return L('the parts of this', '이 기록에 속한 일');
    case 'cameFrom': return L('what this is based on', '이 기록이 나온 바탕');
    case 'ledTo': return L('what came out of this', '여기서 나온 기록');
    case 'replaces': return L('the older record this took over from', '이 기록으로 대체된 옛 기록');
    case 'replacedBy': return L('the newer record that took over', '이 기록을 대체한 기록');
    default: return L('same topic, no order', '같은 주제, 순서 없음');
  }
}

/**
 * The same as a sentence with both records in it, for the link editor. Returns pieces:
 * strings, and `{ record: 'this' | 'other' }` where a title goes, so the titles can be
 * styled. The Korean particles follow the sound each title ends in.
 */
export function linkSentence(key, thisTitle, otherTitle) {
  const self = { record: 'this' };
  const other = { record: 'other' };
  const after = (title, consonant, vowel) => particle(title, consonant, vowel);
  switch (key) {
    case 'conflicts':
      return L([self, ' and ', other, ' contradict each other or overlap.'],
        [self, after(thisTitle, '과', '와') + ' ', other, after(otherTitle, '은', '는') + ' 서로 충돌합니다.']);
    case 'needs':
      return L([other, ' has to be finished before ', self, ' can be.'],
        [other, after(otherTitle, '이', '가') + ' 끝나야 ', self, after(thisTitle, '을', '를') + ' 끝낼 수 있습니다.']);
    case 'unblocks':
      return L([self, ' has to be finished before ', other, ' can be.'],
        [self, after(thisTitle, '이', '가') + ' 끝나야 ', other, after(otherTitle, '을', '를') + ' 끝낼 수 있습니다.']);
    case 'partOf':
      return L([self, ' is a part of ', other, '.'], [self, after(thisTitle, '은', '는') + ' ', other, '의 일부입니다.']);
    case 'contains':
      return L([other, ' is a part of ', self, '.'], [other, after(otherTitle, '은', '는') + ' ', self, '의 일부입니다.']);
    case 'cameFrom':
      return L([self, ' came out of ', other, '.'], [self, after(thisTitle, '은', '는') + ' ', other, '에서 나왔습니다.']);
    case 'ledTo':
      return L([other, ' came out of ', self, '.'], [other, after(otherTitle, '은', '는') + ' ', self, '에서 나왔습니다.']);
    case 'replaces':
      return L([self, ' replaces ', other, '.'], [self, after(thisTitle, '이', '가') + ' ', other, after(otherTitle, '을', '를') + ' 대체합니다.']);
    case 'replacedBy':
      return L([other, ' replaces ', self, '.'], [other, after(otherTitle, '이', '가') + ' ', self, after(thisTitle, '을', '를') + ' 대체합니다.']);
    default:
      return L([self, ' and ', other, ' are about the same topic.'],
        [self, after(thisTitle, '과', '와') + ' ', other, after(otherTitle, '은', '는') + ' 같은 주제를 다룹니다.']);
  }
}
