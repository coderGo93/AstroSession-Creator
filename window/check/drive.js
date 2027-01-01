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
    await until(() => document.querySelectorAll('.card').length == 2, 'collection');
    await log($('main').innerText); document.querySelector('.card').click(); await until(() => $('back'), 'an object');
    await until(() => $('main').innerText.includes('Quick preview from 3 Triband lights'), 'a quick preview'); await wait(700);
    document.querySelector('.night').open = true;
    await until(() => document.querySelectorAll('.grid img').length && [...document.querySelectorAll('.grid img')].every(i => i.naturalWidth > 50), 'the photos of a night');
    await log($('main').innerText); await wait(700); document.querySelector('.grid button').click();
    await until(() => $('viewer').querySelector('img')?.naturalWidth > 50, 'a photo');
    await log($('viewer').innerText); await wait(700); $('viewer').close(); await wait(1500);
    $('tabK').click();
    await until(() => $('main').innerText.includes('Focal ratio'), 'the checkup found N.I.N.A. by itself');
    await log($('main').innerText); await wait(1500);
    document.querySelectorAll('.fold').forEach(d => { d.open = true; }); document.querySelector('#care-collimation button').click();
    await until(() => $('care-collimation').innerText.includes('Today'), 'noted in the checkup'); await wait(700);
    await log('FINISHED');
  } finally { await go('Quit'); }
})();
