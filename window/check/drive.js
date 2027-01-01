// Clicks on the page as a person would. See check.py.
(async () => {
  const {Call} = await import('/wails/runtime.js'), go = (n, ...a) => Call.ByName('main.Window.' + n, ...a);
  const $ = id => document.getElementById(id), lines = [], log = s => { lines.push(s); return go('Report', 'log.txt', lines.join('\n')); };
  const wait = ms => new Promise(r => setTimeout(r, ms));
  const until = async (ready, what) => {
    for (let i = 0; i < 400; i++) { if (ready()) return log('ok: ' + what); await wait(50); }
    await log('TIMEOUT: ' + what + '\n' + document.body.innerText); throw new Error(what);
  };
  const fits = what => until(() => [...$('main').querySelectorAll('*')].every(e => e.closest('.sr') || e.getBoundingClientRect().right <= $('main').getBoundingClientRect().right + 1) && $('main').scrollWidth <= $('main').clientWidth, what + ' fits in the window');
  try {
    await until(() => $('ask').open, 'found the folder of N.I.N.A. and asks about a name');
    await wait(1500); // time for the screenshots
    $('ask').querySelector('.choice').click();
    await until(() => $('run') && !$('run').disabled, 'review'); await fits('the review');
    await log($('main').innerText); await wait(1500);
    $('run').click();
    await until(() => $('end'), 'transferred');
    await log($('main').innerText);
    $('tabC').click();
    await until(() => document.querySelectorAll('.card').length == 3, 'collection'); await fits('the collection');
    await log($('main').innerText); document.querySelector('.card[data-name^="M101"]').click(); await until(() => $('back'), 'an object');
    await until(() => $('main').innerText.includes('Quick preview from 3 Triband lights'), 'a quick preview'); await wait(700);
    document.querySelector('.night').open = true;
    await until(() => document.querySelectorAll('.grid img').length && [...document.querySelectorAll('.grid img')].every(i => i.naturalWidth > 50), 'the photos of a night');
    await log($('main').innerText); await wait(700); document.querySelector('.grid button').click();
    await until(() => $('viewer').querySelector('img')?.naturalWidth > 50, 'a photo');
    await log($('viewer').innerText); await wait(700); $('viewer').close(); await wait(1500);
    $('tabK').click();
    await until(() => $('main').innerText.includes('Focal ratio'), 'the checkup found N.I.N.A. by itself');
    await until(() => $('main').innerText.includes('Doubtful in 1 night'), 'what the logs say');
    await log($('main').innerText); await wait(1500);
    document.querySelectorAll('.fold').forEach(d => { d.open = true; }); await fits('the checkup'); document.querySelector('#care-collimation button').click();
    await until(() => $('care-collimation').innerText.includes('Today'), 'noted in the checkup'); await wait(700);
    document.querySelector('#care-copy button').click(); await until(() => $('choose'), 'the second copy asks for a folder'); await wait(700);
    $('choose').click(); // another drive on GitHub; the same one in most computers
    await until(() => $('copy') || $('main').innerText.includes('same drive'), 'a folder was chosen');
    if ($('copy')) {
      await log($('main').innerText); await wait(700); $('copy').click();
      await until(() => $('end') && $('main').innerText.includes('ready'), 'the second copy is ready'); await wait(700);
      $('end').click(); await until(() => $('care-verify'), 'back in the checkup');
      document.querySelectorAll('.fold').forEach(d => { d.open = true; }); document.querySelector('#care-verify button').click();
      await until(() => $('verify'), 'the copy can be checked'); $('verify').click();
      await until(() => $('end') && $('main').innerText.includes('The second copy is good'), 'the second copy is good'); await log($('main').innerText); await wait(700);
    } else await log('ok: the same drive is refused');
    await log('FINISHED');
  } finally { await go('Quit'); }
})();
