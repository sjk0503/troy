// Insights will show what Troy costs and saves in tokens. A later pass builds it; until
// then this page says what is coming and where the numbers are today.

import { h } from '../dom.js';
import { L } from '../i18n.js';
import { emptyState } from '../components.js';
import { copy } from '../actions.js';

export function InsightsView() {
  return h('div', { class: 'insights', key: 'insights' },
    emptyState({
      icon: 'insights',
      title: L('Insights are on the way', '인사이트는 준비 중입니다'),
      message: L('This page will show how your agents use Troy and what that costs and saves in tokens. Until then the same numbers are one command away.',
        '이 화면에는 에이전트가 Troy를 어떻게 쓰는지, 그로 인해 토큰이 얼마나 들고 얼마나 아껴지는지가 표시될 예정입니다. 그때까지는 같은 수치를 명령 하나로 볼 수 있습니다.'),
      actions: h('button', {
        class: 'code-chip', type: 'button', title: L('Copy this command', '이 명령 복사'),
        onClick: () => copy('troy stats', L('Command copied', '명령을 복사했습니다')),
      }, h('code', null, 'troy stats')),
    }));
}
