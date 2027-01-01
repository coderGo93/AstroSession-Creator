// Clicks on the page as a person would. See check.py.
(async () => {
  const {Call} = await import('/wails/runtime.js'), go = (n, ...a) => Call.ByName('main.Window.' + n, ...a);
  const $ = id => document.getElementById(id), lines = [], log = s => { lines.push(s); return go('Report', 'log.txt', lines.join('\n')); };
  const wait = ms => new Promise(r => setTimeout(r, ms));
  const until = async (ready, what) => {
    for (let i = 0; i < 400; i++) { if (ready()) return log('ok: ' + what); await wait(50); }
    await log('TIMEOUT: ' + what + '\n' + document.body.innerText); throw new Error(what);
  };
  try {
    await until(() => $('ask').open, 'found the folder of N.I.N.A. and asks about a name');
    await wait(1500); // time for the screenshots
    $('ask').querySelector('.choice').click();
    await until(() => $('run') && !$('run').disabled, 'review');
    await log($('main').innerText); await wait(1500);
    $('run').click();
    await until(() => $('end'), 'transferred');
    await log($('main').innerText);
    $('tabC').click();
    await until(() => document.querySelector('.col section'), 'collection');
    await log($('main').innerText); await wait(1500);
    await log('FINISHED');
  } finally { await go('Quit'); }
})();
