// Runs before the page is drawn, so a remembered theme never flashes the other one first.
// A plain script, not a module: modules run only after the document has been parsed.
(function () {
  try {
    var theme = window.localStorage.getItem('troy.theme');
    if (theme === 'light' || theme === 'dark') document.documentElement.setAttribute('data-theme', theme);
    var lang = window.localStorage.getItem('troy.lang');
    if (lang !== 'en' && lang !== 'ko') lang = /^ko/i.test(navigator.language || '') ? 'ko' : 'en';
    document.documentElement.lang = lang;
  } catch (error) {
    // No storage: the system theme and the browser language apply.
  }
})();
