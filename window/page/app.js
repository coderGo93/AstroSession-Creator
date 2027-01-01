import {Call, Events} from '/wails/runtime.js';

const go = (name, ...args) => Call.ByName('main.Window.' + name, ...args);
const $ = id => document.getElementById(id), main = $('main'), foot = $('foot'), dialog = $('ask');

// h creates an element. Text is never read as HTML: names come from files.
function h(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k.startsWith('onfocus')) e.addEventListener(k.slice(2), v);
    else if (k in e) e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...kids.flat(9).filter(x => x != null && x !== false && x !== ''));
  return e;
}
function svg(box, className, ...shapes) {
  const ns = 'http://www.w3.org/2000/svg', e = document.createElementNS(ns, 'svg');
  e.setAttribute('viewBox', box); e.setAttribute('class', className); e.setAttribute('aria-hidden', 'true');
  for (const [tag, attrs] of shapes) {
    const s = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs)) s.setAttribute(k, v);
    e.append(s);
  }
  return e;
}
const check = () => svg('0 0 18 18', 'check', ['path', {d: 'M4 9.5l3.4 3.4L14 5.8'}]);
const dipper = () => {
  const stars = [[8, 30], [38, 18], [62, 28], [86, 36], [92, 64], [136, 66], [142, 34]];
  return svg('0 0 150 84', '', ['path', {d: 'M' + stars.map(p => p.join(' ')).join('L') + 'L86 36', fill: 'none', stroke: 'currentColor', 'stroke-opacity': .35}],
    ...stars.map(([cx, cy], i) => ['circle', {cx, cy, r: i % 3 ? 2.4 : 3.4, fill: 'currentColor'}]));
};
const plural = (n, what) => `${n} ${what}${n == 1 ? '' : 's'}`;
const listed = all => all.filter(x => x).join(', ').replace(/, ([^,]*)$/, ' and $1');
const payload = e => e.data;
// tidy writes the names of folders as they are said.
const tidy = s => s.replace(/Night_\d+ (\w+ \d+), (\d+ to \d+)/g, '$2 $1').replaceAll('_', ' ');

// view is what is on screen: library, transfer, collection or checkup.
let view = '', home = {}, review = null, off = new Set(), offExtras = new Set();
// reading is what the program does for the transfer, also while the collection is
// on screen. Only moving files blocks the rest.
let reading = null, moving = false, kept = null;

const say = text => { $('live').textContent = text; };
const show = (...kids) => { stopPreview(); stopJudging(); main.removeAttribute('aria-busy'); main.replaceChildren(...kids.flat(9).filter(x => x)); main.scrollTop = 0; };
const footer = (...kids) => { foot.hidden = !kids.length; foot.replaceChildren(...kids); };
function fail(e) {
  main.querySelector('.err')?.remove();
  main.prepend(h('div', {className: 'err', role: 'alert'}, String(e?.message ?? e)));
  main.scrollTop = 0;
}

const onMac = navigator.platform.startsWith('Mac');
const patience = onMac ? 'If macOS asks for permission to use the drive, allow it.' : 'The drive is taking long to answer.';
const loadingBar = () => h('div', {className: 'loading', role: 'progressbar', 'aria-label': 'Reading'}, h('i'));

// readingView says at once that something is happening, and how far it is.
function readingView() {
  const now = reading;
  view = 'transfer'; current('T'); footer(); say(now.text);
  show(h('h1', {}, now.text), loadingBar(), h('div', {className: 'sub', id: 'reading'}, now.count || 'Nothing is moved while reading.'));
  main.setAttribute('aria-busy', 'true');
  setTimeout(() => { if (reading == now && !now.count && $('reading')) $('reading').textContent = patience; }, 2500);
}
// task runs a job for the transfer. The answer of an older one is not used.
// At the start, behind is set: the user may already be in the collection.
async function task(text, job, behind) {
  const mine = reading = {text, count: ''};
  if (!behind || !view) { view = 'transfer'; current('T'); }
  const slow = setTimeout(() => { if (reading == mine && view == 'transfer') readingView(); }, 120);
  try { const r = await job(); return reading == mine ? r : undefined; }
  catch (e) { if (reading == mine) throw e; }
  finally { clearTimeout(slow); if (reading == mine) reading = null; }
}
const setMoving = on => { moving = on; $('tabT').disabled = $('tabC').disabled = $('tabK').disabled = $('root').disabled = on; };

function setHome(h2) { home = h2; $('root').textContent = home.Root ? '\u200e' + home.Root : ''; }

// ---- Where the objects are kept

function libraryView(searched) {
  view = 'library'; footer(); current('');
  show(h('h1', {}, 'Where do you keep your objects?'), h('div', {className: 'sub'}, 'It is the AstroPhotography folder, or the one that has it.'),
    searched && h('p', {className: 'lead warn'}, `There is no AstroPhotography folder in ${searched}`),
    searched && h('div', {className: 'acts lead'}, h('button', {className: 'act', id: 'create', onclick: () => library(searched, true)}, 'Start a new one there')),
    h('button', {className: 'empty half', id: 'choose', onclick: chooseLibrary}, dipper(), h('b', {}, 'Drag the folder here, or click'), h('span', {}, 'Nothing is created until your first transfer.')));
}
async function chooseLibrary() {
  if (moving) return;
  try { const dir = await go('Choose', 'library', 'Folder of your objects'); if (dir) await library(dir, false); } catch (e) { fail(e); }
}
async function library(dir, create) {
  try {
    const found = await task('Looking for your objects…', () => go('UseLibrary', dir, create));
    if (!found) return;
    if (!found.Root) return libraryView(found.Searched);
    setHome(found); review = kept = null; await read([]);
  } catch (e) { libraryView(); fail(e); }
}

// ---- The photos

let trouble = null; // why the last reading failed
async function load(text, job, behind) {
  trouble = null;
  try {
    const r = await task(text, job, behind);
    if (!r) return;
    review = r; off.clear(); offExtras = new Set((r.Extras || []).map((x, i) => x.Off ? i : -1));
  } catch (e) { trouble = e; }
  if (view == 'transfer') transferView();
}
const read = (paths, behind) => load(paths.length ? 'Reading your photos…' : 'Looking for new photos…', () => go('Read', paths), behind);
async function choosePhotos() {
  if (moving) return;
  try { const dir = await go('Choose', 'photos', 'Folder with your photos'); if (dir) await read([dir]); } catch (e) { fail(e); }
}
async function chooseLogs() {
  if (moving) return;
  try { const dir = await go('Choose', 'logs', 'Folder with the logs'); if (dir) await load('Reading the logs…', () => go('UseLogs', dir, review.Current)); } catch (e) { fail(e); }
}

const color = i => 'c' + Math.min(i + 1, 6);
function strip() {
  const marks = review.Marks || [];
  if (!marks.length) return null;
  const track = h('div', {className: 'track', role: 'img', 'aria-label': 'When the photos were taken: ' + review.Objects.map((o, i) => `${i + 1}, ${tidy(o.Title)}`).join('; ')});
  const tags = h('div', {className: 'tags', 'aria-hidden': 'true'});
  let last = -9, who = null;
  for (const m of marks) {
    track.append(h('i', {'data-o': m.Object, className: m.Object < 0 ? 'flat' : color(m.Object), title: m.Object < 0 ? 'Flats' : tidy(review.Objects[m.Object].Title), style: `left:${m.From * 100}%;width:${(m.To - m.From) * 100}%`}));
    const at = (m.From + m.To) * 50;
    if (m.Object < 0 || m.Object == who && at - last < 6) continue;
    last = Math.max(at, last + 2.5); who = m.Object;
    tags.append(h('span', {style: `left:${last}%`}, String(m.Object + 1)));
  }
  return h('div', {className: 'strip'}, tags, track, h('div', {className: 'hours'}, review.Hours.map(t => h('span', {}, t))));
}
function light(i) {
  const track = main.querySelector('.track');
  track?.classList.toggle('one', i != null);
  track?.querySelectorAll('i').forEach(e => e.classList.toggle('on', i != null && e.dataset.o == i));
}
const lights = i => ({onmouseenter: () => light(i), onmouseleave: () => light(null), onfocusin: () => light(i), onfocusout: () => light(null)});

const places = () => review?.Others?.length ? h('select', {'aria-label': 'Folder with the photos', onchange: e => e.target.value && read(review.Others[e.target.value - 1].split(' + '))},
  h('option', {value: ''}, (review.Sources || []).join(' + ') || 'Other folders'), review.Others.map((o, i) => h('option', {value: i + 1}, o))) : null;
const remarks = () => (review?.Remarks || []).map(r => h('p', {className: 'lead warn'}, r));

function transferView() {
  if (reading) return readingView();
  view = 'transfer'; current('T');
  reviewView();
  if (!trouble) return;
  fail(trouble);
  if (!review) footer(h('div', {className: 'line'}, h('p', {}, 'Nothing was moved.'), h('button', {className: 'act main', id: 'retry', onclick: start}, 'Try again')));
}
function reviewView() {
  if (!review?.Objects?.length && !review?.Extras?.length) {
    footer();
    return show(h('h1', {className: 'sr'}, 'Transfer'), remarks(), review?.Others?.length ? h('div', {className: 'sub'}, 'Used before:', places()) : null,
      h('button', {className: 'empty' + (review?.Remarks?.length || review?.Others?.length ? ' half' : ''), id: 'choose', onclick: choosePhotos}, dipper(), h('b', {}, 'Drag your photos folder here, or click'), h('span', {}, 'From any camera or program. Nothing moves until you confirm.')));
  }
  const objects = review.Objects || [], extras = review.Extras || [];
  const rows = objects.map((o, i) => h('li', lights(i), h('div', {className: 'obj'},
    h('input', {type: 'checkbox', id: 'o' + i, checked: !o.Left && !off.has(i), disabled: o.Left, onchange: e => { e.target.checked ? off.delete(i) : off.add(i); ready(); }}),
    h('label', {className: 'what', htmlFor: 'o' + i}, h('span', {className: 'name'}, h('span', {className: 'num ' + color(i)}, String(i + 1)), tidy(o.Title)),
      o.Gear && h('div', {className: 'bits'}, o.Gear),
      (o.Filters || []).map(f => h('div', {className: 'bits'}, `${f.Name}, ${plural(f.Count, 'photo')}`)),
      (o.Warnings || []).map(w => h('div', {className: 'warn'}, w.replace('NO FLATS for:', 'No flats for'))),
      h('div', {className: 'bits'}, o.Left ? 'Left for later. It stays in the source' : o.Before ? `You already have ${o.Before}` : 'First time you capture it')),
    h('div', {className: 'time', id: 's' + i}, o.Left ? '' : [o.Hours, h('small', {}, plural(o.Lights, 'light'))]))));
  // What the files do not say is written here. The rest needs nothing.
  const field = (i, what, value, label) => h('input', {className: 'field', id: `v${what}${i}`, value, placeholder: label, 'aria-label': label, oninput: ready});
  const extra = (v, i) => h('li', {}, h('div', {className: 'obj'},
    h('input', {type: 'checkbox', id: 'v' + i, checked: !offExtras.has(i), onchange: e => { e.target.checked ? offExtras.delete(i) : offExtras.add(i); ready(); }}),
    h('div', {className: 'what'}, h('label', {className: 'name', htmlFor: 'v' + i}, v.Sure ? tidy(v.Object) : `What is in these ${v.What}s?`),
      !v.Sure && field(i, 'Object', '', 'Jupiter, Moon…'), !v.Camera && field(i, 'Camera', '', 'Camera, such as ASI585MC Pro'),
      h('div', {className: 'bits'}, [v.When, v.Program, v.Camera != v.Program && v.Camera, v.Detail, v.Hint && `folder ${v.Hint}`].filter(x => x).join(', '))),
    h('div', {className: 'time', id: 's' + (objects.length + i)}, plural(v.Count, v.What), h('small', {}, v.Size))));
  const kindsOf = [...new Set(extras.map(x => x.Kind))];
  const nights = review.Nights?.length > 1 && h('select', {'aria-label': 'Night', id: 'nights', onchange: e => load('Reading that night…', () => go('Look', +e.target.value))},
    review.Nights.map((n, i) => h('option', {value: i, selected: i == review.Current}, n)));
  const shared = Math.max(0, ...objects.map(o => o.Flats + o.Logs));
  const places2 = places();
  show(h('div', {className: 'top'}, h('h1', {}, objects.length ? 'Night of ' + review.Night : kindsOf.length == 1 ? `${kindsOf[0]} to transfer` : 'To transfer'), h('button', {className: 'zone', id: 'other', onclick: choosePhotos}, h('b', {}, 'Use another folder'), h('span', {}, 'Drag it here or click'))),
    (objects.length > 0 || places2) && h('div', {className: 'sub'}, objects.length > 0 && `${review.Size} to transfer`, nights, places2),
    remarks(), strip(), h('ul', {}, rows),
    kindsOf.map(kind => [(objects.length > 0 || kindsOf.length > 1) && h('h2', {}, kind), h('ul', {}, extras.map((x, i) => x.Kind == kind && extra(x, i)))]),
    shared > 0 && h('p', {className: 'note', ...lights(-1)}, h('span', {className: 'key flat'}), `${plural(shared, 'flat and log file')} ${shared == 1 ? 'is' : 'are'} copied with each object that uses ${shared == 1 ? 'it' : 'them'}.`),
    review.Answered && h('button', {className: 'link lead', id: 'again', onclick: () => load('Reading your photos…', () => go('AskAgain', review.Current))}, 'Change my answers'),
    h('details', {}, h('summary', {}, 'Details'), h('p', {}, 'From: ' + review.Sources.join(' + ')),
      h('p', {}, 'Logs: ' + (review.Logs || 'none found'), ' ', h('button', {className: 'link', onclick: chooseLogs}, 'Choose the logs folder')),
      objects.filter(o => !o.Left).map((o, i) => [h('p', {}, `${o.Title}, to: ${o.To}`), (o.Notes || []).map(n => h('p', {}, n))])));
  ready();
}
const chosenExtras = () => (review.Extras || []).map((v, i) => ({N: i, Object: $('vObject' + i)?.value.trim() ?? v.Object, Camera: $('vCamera' + i)?.value.trim() ?? v.Camera})).filter(v => !offExtras.has(v.N));
const chosen = () => (review.Objects || []).map((o, i) => i).filter(i => !off.has(i) && !review.Objects[i].Left);

let asking = 0;
async function ready() {
  const ids = chosen(), extras = chosenExtras(), turn = ++asking, blank = extras.some(v => !v.Object || !v.Camera);
  const counts = {};
  for (const v of extras) { const x = review.Extras[v.N]; counts[x.What] = (counts[x.What] || 0) + x.Count; }
  const what = listed([ids.length && plural(ids.length, 'object'), ...Object.entries(counts).map(([name, n]) => plural(n, name))]);
  const button = h('button', {className: 'act main', id: 'run', disabled: true, onclick: run}, what ? `Transfer ${what}` : 'Choose what to transfer');
  const note = h('p', {}, 'Each original is removed only after its copy is checked.');
  footer(h('div', {className: 'line'}, note, button));
  if (!what) return;
  if (blank) { note.textContent = 'Write what is missing, or uncheck it.'; return; }
  try {
    const missing = await go('Missing', ids, extras);
    if (turn != asking) return;
    if (missing) { note.className = 'warn'; note.textContent = `Not enough space: ${missing} are missing on the destination drive.`; } else button.disabled = false;
  } catch (e) { if (turn == asking) fail(e); }
}

// ---- Moving

let running = [];
async function run() {
  if (moving || reading) return;
  const ids = chosen(), extras = chosenExtras(), titles = [...(review.Objects || []).map(o => o.Title), ...(review.Extras || []).map((v, i) => $('vObject' + i)?.value.trim() || v.Object)];
  running = titles;
  setMoving(true);
  main.querySelectorAll('input,select,button').forEach(e => { e.disabled = true; });
  [...ids, ...extras.map(v => (review.Objects || []).length + v.N)].forEach(i => $('s' + i).replaceChildren('Waiting'));
  footer(h('div', {className: 'prog', role: 'progressbar', 'aria-label': 'Transfer', 'aria-valuemin': 0, 'aria-valuemax': 100, id: 'bar'}, h('i')),
    h('div', {className: 'nums'}, h('span', {id: 'now'}, 'Starting'), h('span', {id: 'left', className: 'bits'}, 'Keep the drive connected')));
  say('Transfer started');
  try { const r = await go('Transfer', ids, extras); setMoving(false); r.OK ? done(r) : stopped(r.Problems || [], r.Left); } catch (e) { setMoving(false); stopped([String(e?.message ?? e)], null); }
}
Events.On('step', e => {
  const s = payload(e), bar = $('bar'), cell = $('s' + s.Object);
  if (!bar) return;
  bar.firstChild.style.transform = `scaleX(${s.Fraction})`; bar.setAttribute('aria-valuenow', Math.round(s.Fraction * 100));
  $('now').textContent = `${Math.round(s.Fraction * 100)}%`;
  if (s.Text) $('left').textContent = `${tidy(running[s.Object])}: ${s.Text}`;
  if (s.Done) { cell.replaceChildren(check(), 'Done'); cell.classList.add('good'); } else cell.textContent = 'Moving';
});
Events.On('reading', e => { if (reading) reading.count = payload(e); const line = $('reading'); if (line && reading) line.textContent = payload(e); });
Events.On('busy', () => { const text = 'The window can close when this finishes'; if ($('now')) $('now').textContent = text; say(text); });

function done(r) {
  const rest = [r.Left && plural(r.Left, 'light'), ...(r.Rest || [])].filter(x => x), left = rest.length;
  say('Transfer finished');
  review = kept = null;
  show(h('h1', {}, 'Done. All is in place'), h('div', {className: 'sub'}, plural(r.Files, 'file')),
    h('ul', {}, r.Arrived.map(a => h('li', {}, h('div', {className: 'obj'}, check(), h('div', {}, h('div', {className: 'name'}, tidy(a.Title)), a.Total && h('div', {className: 'bits'}, 'You now have ' + a.Total)))))),
    r.Problems?.length && h('div', {className: 'list warn'}, r.Problems.map(p => h('div', {}, p))),
    left > 0 && h('p', {className: 'note'}, `Still in the source: ${listed(rest)}.`));
  footer(h('div', {className: 'line'}, h('p', {}, r.Drives?.length ? 'Ejecting closes this window.' : 'You can eject the drive from your computer.'), h('div', {className: 'acts'},
    h('button', {className: 'act', onclick: () => go('Show', r.Folder).catch(fail)}, 'Open folder'),
    r.Spare && h('button', {className: 'act', id: 'spare', onclick: spareView}, 'Make the second copy'),
    !left && r.Drives?.length > 0 && h('button', {className: 'act', id: 'eject', onclick: () => go('Eject').catch(fail)}, `Eject ${r.Drives.join(' and ')}`),
    left > 0 && h('button', {className: 'act', onclick: () => go('Quit')}, 'Close'),
    h('button', {className: 'act main', id: 'end', onclick: () => left ? load('Reading your photos…', () => go('Look', 0)) : go('Quit')}, left ? 'See the rest' : 'Close'))));
  main.focus();
}
const isPath = s => /^(\/|[A-Za-z]:|\\\\)/.test(s);
function stopped(problems, left) {
  say('The transfer stopped');
  review = kept = null;
  show(h('h1', {}, 'The transfer stopped'), left != null && h('div', {className: 'sub'}, `${plural(left, 'light')} ${left == 1 ? 'is' : 'are'} still in the source.`),
    h('p', {className: 'lead'}, 'What did not arrive is still in its place. Is the drive connected, and does it have space? Trying again goes on with what is missing.'),
    h('div', {className: 'list warn', id: 'problems'}, problems.filter(p => !isPath(p) && !p.startsWith('Run the program again')).map(p => h('div', {}, p))),
    problems.some(isPath) && h('details', {}, h('summary', {}, 'Which files'), problems.filter(isPath).map(p => h('p', {}, p))));
  footer(h('div', {className: 'line'}, h('p', {}, 'Each original is removed only after its copy is checked.'), h('button', {className: 'act main', id: 'retry', onclick: start}, 'Try again')));
  main.focus();
}

// ---- What only the user can decide

let answered = true;
Events.On('question', e => {
  const q = payload(e), options = (q.Options || []).filter(o => o.N > 0), none = (q.Options || []).some(o => o.N == 0);
  answered = false;
  const reply = (text, ok = true) => { if (answered) return; answered = true; dialog.close(); go('Answer', text, ok); };
  const defaults = (q.Default || '').split(',');
  const note = o => o.Note && h('small', {}, o.Note);
  const big = (text, onclick, first) => h('button', {className: 'act' + (first ? ' main' : ''), onclick}, text);
  let body, acts = [];
  if (q.Kind == 'yesno') acts = [big('No', () => reply('n')), big('Yes', () => reply('y'), true)];
  else if (q.Kind == 'one') {
    body = h('div', {className: 'choices'}, options.map(o => h('button', {className: 'choice', onclick: () => reply(String(o.N))}, h('span', {}, o.Text), note(o))));
    if (none) acts = [big('None', () => reply('0'))];
  } else if (q.Kind == 'several') {
    const go2 = big('Use these', () => reply([...body.querySelectorAll(':checked')].map(x => x.value).join(',')), true);
    body = h('div', {className: 'choices', onchange: () => { go2.disabled = !body.querySelector(':checked'); }},
      options.map(o => h('label', {className: 'choice'}, h('input', {type: 'checkbox', value: o.N, checked: defaults.includes(String(o.N))}), h('span', {}, o.Text), note(o))));
    go2.disabled = !body.querySelector(':checked');
    acts = [none && big('None', () => reply('0')), go2];
  } else {
    const field = h('input', {className: 'field', 'aria-label': q.Label, placeholder: q.Label, autofocus: true, onkeydown: e => { if (e.key == 'Enter' && field.value.trim()) reply(field.value.trim()); }});
    body = field;
    acts = [big('Continue', () => field.value.trim() ? reply(field.value.trim()) : field.focus(), true)];
  }
  dialog.replaceChildren(h('h2', {id: 'askTitle'}, q.About), (q.Messages || []).map(m => h('p', {}, m.Text)).reduce((all, p) => (all.append(p), all), h('div')),
    q.Kind == 'yesno' ? h('p', {}, h('b', {}, q.Label)) : '', body || h('div', {className: 'choices'}),
    h('div', {className: 'line'}, h('button', {className: 'link', id: 'later', onclick: () => reply('', false)}, 'Leave it for later'), h('div', {className: 'acts'}, acts.filter(x => x))));
  dialog.oncancel = ev => { ev.preventDefault(); reply('', false); };
  if (!dialog.open) dialog.showModal();
});

// The quick preview of the object on screen, while it is being made.
let previewing = null;
function stopPreview() { if (previewing) { previewing = null; go('StopPreview'); } }
Events.On('preview', e => { const s = payload(e); if (previewing?.object == s.Object) previewing.step(s); });

// ---- The collection, in three steps: the objects, one object, one photo

const firstPhotos = 24, kinds = [['Lights', 'Lights'], ['Doubt', 'To check'], ['Rejected', 'Rejected'], ['Flats', 'Flats']];

// How each night went. One is read at a time, in the order they were opened.
let judging = [];
function nextNight() { if (judging.length) go('Judge', judging[0].key).catch(e => judging[0]?.show({Problem: String(e?.message ?? e), Done: true})); }
function judge(key, show) {
  judging.push({key, show: r => { show(r); if (r.Done) { judging.shift(); nextNight(); } }});
  if (judging.length == 1) nextNight();
}
function stopJudging() { if (judging.length) { judging = []; go('StopJudging'); } }
Events.On('night', e => { const r = payload(e); if (judging[0]?.key == r.Night) judging[0].show(r); });

// nightGraph has a bar for each photo and, below, how well it guided.
function nightGraph(r, look) {
  const pct = v => `${Math.max(0, Math.min(v, 1)) * 100}%`, worst = Math.max(...r.Photos.map(p => p.Guide), 0);
  const top = Math.max(2, Math.ceil(worst)), tell = h('p', {className: 'bits tell'});
  const usual = 'Each bar is a photo. Higher is more stars. Choose one to see it.';
  tell.textContent = usual;
  const words = p => [p.Time, p.Stars > 0 && `${Math.round(p.Stars * 100)}% of the usual stars`, p.Guide > 0 && `guiding ${p.Guide.toFixed(2)}″`, p.Doubt].filter(x => x).join(', ');
  const row = (name, kind, bar) => h('div', {className: 'plot ' + kind}, h('span', {className: 'bits'}, name), h('div', {className: 'bars'}, r.Photos.map((p, i) => bar(p) != null && h('i', {
    className: p.Doubt ? 'doubt' : '', style: `left:${pct(p.At)};width:max(${p.Width * 100}% - 1px, 2px)`, onmouseenter: () => { tell.textContent = words(p); }, onclick: () => look(p)}, h('b', {style: `height:${pct(bar(p))}`}))),
    (r.Moments || []).map(m => h('u', {style: `left:${pct(m.At)}`, title: m.Text}))));
  const moments = [...new Set((r.Moments || []).map(m => m.Text))];
  return h('div', {className: 'graph', 'aria-hidden': 'true', onmouseleave: () => { tell.textContent = usual; }},
    row('Stars', 'stars', p => p.Stars / 1.25), worst > 0 && row(`Guiding, 0 to ${top}″`, 'guide', p => p.Guide > 0 ? p.Guide / top : null),
    h('div', {className: 'hours'}, h('span', {}, r.From), h('span', {}, r.To)), tell,
    moments.length > 0 && h('p', {className: 'bits'}, 'Lines: ' + moments.join(', ')));
}

// nightPhotos shows the photos of a night, one kind at a time.
async function nightPhotos(night, box) {
  box.replaceChildren(h('p', {className: 'bits'}, 'Reading the photos…'));
  let all;
  try { all = await go('Photos', night.Key) || []; } catch (e) { return box.replaceChildren(h('p', {className: 'warn'}, String(e?.message ?? e))); }
  const doubt = new Map();
  const of = kind => all.filter(p => kind == 'Doubt' ? doubt.has(p.ID) : p.Kind == kind);
  let groups, picked;
  const regroup = () => { groups = kinds.map(([kind, name]) => [kind, name, of(kind)]).filter(g => g[2].length); };
  regroup();
  const grid = h('div', {className: 'grid'});
  const pick = (kind, from = 0) => {
    picked = kind;
    const [, name, list] = groups.find(g => g[0] == kind), count = from ? list.length : firstPhotos;
    tabs.querySelectorAll('button').forEach(b => b.setAttribute('aria-pressed', b.dataset.kind == kind));
    const cells = list.slice(0, count).map((p, i) => h('button', {title: p.Name, 'aria-label': `${name} ${i + 1}${p.Time && ', ' + p.Time}`, onclick: () => viewer(list, i, seen => grid.children[seen] || more)}, photo(p, 120, ''), h('span', {}, p.Time || i + 1), doubt.has(p.ID) && h('span', {className: 'warn'}, doubt.get(p.ID))));
    grid.replaceChildren(...cells);
    more.hidden = list.length <= count; more.textContent = `Show all ${list.length}`; more.onclick = () => { pick(kind, count); grid.children[count]?.focus(); };
  };
  const tabs = h('div', {className: 'kinds', role: 'group', 'aria-label': 'Photos'});
  const drawTabs = () => tabs.replaceChildren(...groups.map(([kind, name, list]) => h('button', {'data-kind': kind, onclick: () => pick(kind)}, `${name} ${list.length}`)));
  drawTabs();
  const how = h('div', {className: 'how'});
  const showNight = r => {
    if (r.Problem) return how.replaceChildren(h('p', {className: 'bits'}, r.Problem));
    if (!r.Done) return how.replaceChildren(h('p', {className: 'bits'}, `Seeing how the night went: ${r.Seen} of ${r.Total} photos…`));
    if (!r.Photos?.length && !r.Notes?.length) return how.replaceChildren();
    for (const p of r.Photos || []) if (p.Doubt) { doubt.set(p.ID, p.Doubt); const mine = all.find(a => a.ID == p.ID); if (mine) mine.Doubt = p.Doubt; }
    const lights = of('Lights'), look = p => { const at = lights.findIndex(a => a.ID == p.ID); if (at >= 0) viewer(lights, at, () => tabs.firstChild); };
    how.replaceChildren(...[
      h('p', {}, !r.Compared ? 'There are too few photos or stars to compare them.' : r.Doubtful ? `${r.Useful} of ${r.Hours} look good. ${plural(r.Doubtful, 'photo')} to check before stacking.` : `All ${r.Hours} look good.`, r.Guide && ` Guiding: ${r.Guide}.`),
      r.Compared && nightGraph(r, look),
      r.Notes?.length > 0 && h('ul', {className: 'notes'}, r.Notes.map(n => h('li', {className: 'warn'}, n)))].filter(x => x));
    // The photos stay as they were: how many, and the one in use.
    const at = [...grid.children].indexOf(document.activeElement), on = tabs.contains(document.activeElement);
    regroup(); drawTabs(); pick(picked, grid.children.length > firstPhotos ? grid.children.length : 0);
    if (at >= 0) grid.children[at]?.focus(); else if (on) tabs.querySelector('[aria-pressed=true]')?.focus();
  };
  const more = h('button', {className: 'link'});
  box.replaceChildren(how, tabs, grid, more);
  if (of('Lights').length) { showNight({Seen: 0, Total: of('Lights').length}); judge(night.Key, showNight); }
  groups.length ? pick(groups[0][0]) : box.replaceChildren(h('p', {className: 'bits'}, 'No photos in this folder.'));
}

// viewer shows one photo large. The arrows go to the others; Esc goes back to
// the page, to the button that origin gives for the last photo seen.
function viewer(list, at, origin) {
  const box = $('viewer'), image = h('div', {className: 'stage'}), text = h('div', {}), count = h('span', {className: 'bits'});
  const side = () => Math.max(innerWidth, innerHeight);
  const turn = by => { if (at + by >= 0 && at + by < list.length) { at += by; draw(); } };
  const back = h('button', {className: 'act', onclick: () => turn(-1)}, 'Previous'), next = h('button', {className: 'act', onclick: () => turn(1)}, 'Next');
  const opener = h('button', {className: 'act', onclick: () => open(list[at].Path)}, 'Open in its app');
  const draw = () => {
    const p = list[at];
    opener.hidden = !p.Path;
    image.replaceChildren(photo(p, side(), p.Name));
    text.replaceChildren(h('b', {}, p.Name), h('div', {className: 'bits'}, [p.Time, p.How].filter(x => x).join(', '), p.Doubt && h('span', {className: 'warn'}, `. To check: ${p.Doubt.toLowerCase()}`)));
    count.textContent = `${at + 1} of ${list.length}`;
    back.setAttribute('aria-disabled', at == 0); next.setAttribute('aria-disabled', at == list.length - 1);
    say(`${at + 1} of ${list.length}, ${p.Name}`);
    if (list[at + 1]) new Image().src = picture(list[at + 1], side()); // ready for the next arrow
  };
  box.replaceChildren(image, h('div', {className: 'line'}, text, h('div', {className: 'acts'}, list.length > 1 && [count, back, next],
    opener, h('button', {className: 'act', onclick: () => box.close()}, 'Close'))));
  box.onkeydown = e => { const by = {ArrowLeft: -1, ArrowRight: 1}[e.key]; if (by) { e.preventDefault(); turn(by); } };
  box.onclick = e => { if (e.target == box) box.close(); };
  box.onclose = () => { image.replaceChildren(); const from = origin(at); from?.focus(); from?.scrollIntoView({block: 'nearest'}); };
  draw(); box.showModal(); (list.length > 1 ? next : box.querySelector('.act')).focus();
}


let order = 'last', only = '',  opened = null;
const picture = (p, side) => `/picture?id=${encodeURIComponent(p.ID)}&side=${Math.round(side * Math.min(devicePixelRatio || 1, 2))}`;
// A picture that cannot be read leaves its place to the drawing.
const photo = (p, side, alt) => h('img', {src: picture(p, side), alt, loading: 'lazy', decoding: 'async', onerror: e => e.target.replaceWith(dipper())});
const open = path => go('Show', path).catch(e => { $('viewer').close(); fail(e); });

// The list that was already read is shown at once, and read again behind.
async function collectionView() {
  view = 'collection';
  kept ? objectsView() : waitingView();
  try { await collect(); if (view == 'collection' && !opened && kept) objectsView(opened, true); }
  catch (e) { if (view == 'collection' && !opened) { if (!kept) show(h('h1', {}, 'Your collection'), h('button', {className: 'act lead', onclick: collectionView}, 'Try again')); fail(e); } }
}
let collecting = null, opening = null; // opening: where the objects are is not known yet
function collect() {
  collecting ||= (async () => {
    await opening;
    let c;
    do { c = await go('Collection'); } while (c.Root != home.Root); // another was chosen meanwhile
    kept = c;
    await recheck();
  })().finally(() => { collecting = null; });
  return collecting;
}
// waitingView has the shape of the list that will come.
function waitingView() {
  opened = null; current('C'); footer(); say('Reading your collection');
  show(h('h1', {}, 'Your collection'), h('div', {className: 'sub', id: 'collecting'}, 'Reading your photos…'),
    h('ul', {className: 'kept', 'aria-hidden': 'true'}, [0, 1, 2, 3, 4].map(i => h('li', {}, h('div', {className: 'card ghost', style: `animation-delay:${i * 90}ms`}, h('span', {className: 'thumb'}), h('span', {}, h('i'), h('i')), h('span', {}, h('i'), h('i')))))));
  main.setAttribute('aria-busy', 'true');
  const line = $('collecting');
  setTimeout(() => { if (line.isConnected && line.textContent == 'Reading your photos…') line.textContent = patience; }, 2500);
}
Events.On('collecting', e => { if ($('collecting')) $('collecting').textContent = `${plural(payload(e), 'photo')} read…`; });

const orders = {
  last: ['Last photographed', () => 0], // as they come
  hours: ['Most hours', (a, b) => b.Seconds - a.Seconds],
  name: ['Name', (a, b) => tidy(a.Name).localeCompare(tidy(b.Name), undefined, {numeric: true})],
};
// clips are the pictures that came with the videos.
function clips(v) {
  const row = h('div', {className: 'clips'}, v.Pictures.slice(0, 6).map((p, i) => h('button', {title: p.Name, 'aria-label': p.Name, onclick: () => viewer(v.Pictures, i, at => row.children[Math.min(at, row.children.length - 1)])}, photo(p, 72, ''))));
  return row;
}
function objectsView(back, again) {
  const scroll = again ? main.scrollTop : 0, focused = again && document.activeElement?.dataset?.name;
  view = 'collection'; opened = null; current('C'); footer();
  const c = kept;
  const films = c.Videos?.length > 0 && [h('h2', {}, 'Videos'), h('ul', {}, c.Videos.map(v => h('li', {}, h('div', {className: 'film'}, h('div', {}, h('div', {className: 'name'}, tidy(v.Name)), h('div', {className: 'bits'}, v.With),
    v.Pictures?.length > 0 && clips(v),
    h('button', {className: 'link', 'aria-label': `Open the folder of ${v.Name}`, onclick: () => go('Show', v.Folder).catch(fail)}, 'Open folder')),
    h('div', {className: 'time'}, plural(v.Count, 'video'), h('small', {}, plural(v.Days, 'night')), h('small', {}, v.Size))))))];
  if (!c.Objects?.length) return show(h('h1', {}, films ? 'Your collection' : 'Nothing here yet'), !films && h('p', {className: 'lead'}, 'Your objects appear here after the first transfer.'), films);
  // The same object with several equipments is once, with all its hours.
  const all = [...new Set(c.Objects.flatMap(o => o.Setups.map(s => s.With)))].sort();
  if (!all.includes(only)) only = '';
  const seen = o => only ? {...o, ...(({Seconds, Hours, Nights, Size}) => ({Seconds, Hours, Nights, Size}))(o.Setups.find(s => s.With == only)), Setups: o.Setups.filter(s => s.With == only)} : o;
  const sorted = c.Objects.filter(o => !only || o.Setups.some(s => s.With == only)).map(o => [o, seen(o)]).sort((a, b) => orders[order][1](a[1], b[1]));
  const sum = sorted.reduce((n, [, s]) => n + s.Seconds, 0) / 60;
  show(h('div', {className: 'top'}, h('h1', {}, `${only ? `${Math.floor(sum / 60)}h ${String(Math.round(sum % 60)).padStart(2, '0')}m` : c.Hours} of light`),
      h('div', {className: 'acts'}, all.length > 1 && h('select', {id: 'only', 'aria-label': 'Equipment', onchange: e => { only = e.target.value; objectsView(); $('only').focus(); }},
        h('option', {value: ''}, 'All equipment'), all.map(name => h('option', {value: name, selected: name == only}, name))),
      c.Objects.length > 1 && h('select', {id: 'order', 'aria-label': 'Order', onchange: e => { order = e.target.value; objectsView(); $('order').focus(); }},
        Object.entries(orders).map(([key, [name]]) => h('option', {value: key, selected: key == order}, name))))),
    h('div', {className: 'sub'}, plural(sorted.length, 'object') + (only ? '' : `, ${plural(c.Lights, 'light')}, ${c.Size}`)),
    c.Problem && h('p', {className: 'warn'}, c.Problem),
    c.Unreadable > 0 && h('p', {className: 'warn'}, `${plural(c.Unreadable, 'photo')} could not be read and ${c.Unreadable == 1 ? 'is' : 'are'} not in the totals.`),
    h('ul', {className: 'kept'}, sorted.map(([o, s]) => h('li', {}, h('button', {className: 'card', 'data-name': o.Name, onclick: () => objectView(o)},
      h('span', {className: 'thumb'}, o.Pictures?.length || o.Preview?.Picture ? photo(o.Pictures?.[0] || o.Preview.Picture, 96, '') : dipper()),
      h('span', {}, h('b', {}, tidy(o.Name)), h('span', {className: 'bits'}, [...new Set(s.Setups.flatMap(x => (x.Filters || []).map(f => f.Name)))].join(', ')),
        all.length > 1 && h('span', {className: 'bits'}, 'With ' + s.Setups.map(x => x.With).join(' and ')),
        o.New > 0 && h('span', {className: 'new'}, `${plural(o.New, 'new night')} since your final picture`),
        o.NoFlats?.length > 0 && h('span', {className: 'warn'}, `${plural(o.NoFlats.length, 'night')} without all the flats`)),
      h('span', {className: 'time'}, s.Hours, h('small', {}, !only && o.Goal > 0 && `of ${o.Goal}h, `, plural(s.Nights, 'night')), h('small', {}, s.Size), h('small', {}, tidy(o.Last))))))), !only && films);
  if (back || focused) [...main.querySelectorAll('.card')].find(e => e.dataset.name == (back || focused))?.focus();
  if (again) main.scrollTop = scroll;
}

// notesOf is the only part of the collection that is written. It is saved when
// the field is left.
function notesOf(o) {
  const goal = h('input', {className: 'field', id: 'goal', type: 'number', min: 0, max: 10000, step: 'any', value: o.Goal || '', placeholder: 'None'});
  const text = h('textarea', {className: 'field', id: 'note', rows: 2, value: o.Note || '', placeholder: 'What is missing, how you processed it…'});
  const bar = h('div', {className: 'bar'}, h('i')), left = h('span', {className: 'bits', role: 'status'});
  const draw = () => {
    bar.hidden = !(o.Goal > 0); if (bar.hidden) return left.textContent = 'hours';
    const missing = o.Goal - o.Seconds / 3600;
    bar.firstChild.style.width = `${Math.min(o.Seconds / 36 / o.Goal, 100)}%`;
    left.textContent = missing > 0 ? `hours. ${missing >= 1 ? Math.round(missing * 10) / 10 + 'h' : Math.ceil(missing * 60) + 'm'} to go` : 'hours. You have them';
  };
  const save = async () => {
    const hours = Number(goal.value) || 0;
    if (hours == (o.Goal || 0) && text.value.trim() == (o.Note || '')) return;
    try { await go('Note', o.Name, hours, text.value); } catch (e) { return fail(e); }
    for (const x of [o, kept?.Objects?.find(k => k.Name == o.Name)]) if (x) { x.Goal = hours; x.Note = text.value.trim(); }
    draw(); say('Saved');
  };
  goal.onchange = text.onchange = save;
  draw();
  const copy = h('button', {className: 'link', onclick: async () => { copy.textContent = await go('Copy', o.AstroBin) ? 'Copied. Choose the filters in AstroBin' : 'It could not be copied'; }}, 'Copy the nights for AstroBin');
  return h('section', {className: 'plan'}, h('h2', {}, 'Goal and notes'), h('div', {className: 'goal'}, h('label', {htmlFor: 'goal'}, 'Goal'), goal, left), bar, h('label', {className: 'sr', htmlFor: 'note'}, 'Notes'), text, copy);
}

function objectView(o) {
  view = 'collection'; opened = o; footer();
  const finals = o.Pictures || [], quick = o.Preview;
  let shown = null;
  const pictures = () => quick?.Picture ? [...finals, quick.Picture] : finals;
  const frame = h('button', {className: 'frame', onclick: () => {
    if (shown.ID) viewer(pictures(), pictures().findIndex(p => p.ID == shown.ID), seen => { choose(pictures()[seen]); return frame; });
  }});
  const tiles = h('div', {className: 'others', role: 'group', 'aria-label': 'Pictures'});
  const caption = h('span', {}), progress = h('div', {className: 'prog', hidden: true, 'aria-hidden': 'true'}, h('i'));
  const choose = p => {
    shown = p;
    const isQuick = p == quick || p == quick?.Picture;
    frame.replaceChildren(p.ID ? photo(p, 900, `${tidy(o.Name)}: ${p.Name}`) : h('div', {className: 'making'}, dipper()), caption);
    caption.textContent = isQuick ? quickText() : p.Name;
    drawTiles();
    if (isQuick && !quick.Picture && !previewing && !quick.Problem) makePreview();
  };
  const tile = (p, name) => h('button', {title: name, 'aria-label': name, 'aria-pressed': shown == p, onclick: () => { choose(p); tiles.querySelector('[aria-pressed=true]')?.focus(); }}, p.ID ? photo(p, 72, '') : dipper(), p == quick || p == quick?.Picture ? h('span', {}, 'Preview') : '');
  const drawTiles = () => { if (finals.length + !!quick > 1) tiles.replaceChildren(...finals.map(p => tile(p, p.Name)), ...(quick ? [tile(quick.Picture || quick, 'Quick preview')] : [])); };
  const quickText = () => {
    const all = `${quick.Total} ${quick.What}`;
    if (quick.Problem) return `No quick preview: ${quick.Problem}.`;
    if (previewing) return quick.Picture ? `Quick preview with ${quick.Used} of ${all}. It keeps improving…` : `Making a quick preview: ${quick.Seen || 0} of ${all}…`;
    return quick.Used < quick.Total ? `Quick preview from ${quick.Used} of ${all}. The others are cloudy or do not match.` : `Quick preview from ${all}`;
  };
  const makePreview = () => {
    previewing = {object: o.Name, step: s => {
      const showing = shown == quick || shown == quick.Picture;
      const better = s.Picture && s.Picture.ID != quick.Picture?.ID;
      Object.assign(quick, {Used: s.Used, Seen: s.Seen, Problem: s.Problem});
      progress.hidden = s.Done; progress.firstChild.style.transform = `scaleX(${s.Seen / s.Total})`;
      if (s.Done) { previewing = null; say(quickText()); }
      if (!better) { if (showing) caption.textContent = quickText(); return; }
      // The next one replaces it only when it is ready, so that it does not blink.
      const ready = new Image();
      ready.onload = () => { const now = shown == quick || shown == quick.Picture; quick.Picture = s.Picture; if (now) choose(s.Picture); else drawTiles(); };
      ready.src = picture(s.Picture, 900);
    }};
    caption.textContent = quickText(); progress.hidden = false;
    go('Preview', o.Name).catch(e => { previewing = null; progress.hidden = true; quick.Problem = String(e?.message ?? e); caption.textContent = quickText(); });
  };
  show(h('button', {className: 'link', id: 'back', onclick: () => objectsView(o.Name)}, 'All your objects'),
    h('div', {className: 'top'}, h('h1', {}, tidy(o.Name)), h('div', {className: 'acts'}, o.Folders.map((f, i) => h('button', {className: 'act', onclick: () => open(f)}, o.Folders.length > 1 ? `Open folder ${i + 1}` : 'Open folder')))),
    h('div', {className: 'sub'}, `${o.Hours} in ${plural(o.Nights, 'night')}, ${o.Size}. Last: ${tidy(o.Last)}`),
    o.New > 0 && h('p', {className: 'new'}, `${plural(o.New, 'new night')} since your final picture. It may be time to process it again.`),
    (finals.length || quick) && [frame, progress, tiles],
    !finals.length && h('p', {className: 'bits'}, 'When you save a JPG or PNG in its Final folder, you will see it here.'),
    h('section', {}, h('h2', {}, 'Light by filter'), (o.Setups || []).map(s => [s.Gear && h('div', {className: 'gear'}, s.Gear, s.Guide && h('span', {className: 'bits'}, `, guided with ${s.Guide}`), s.Angle && h('div', {className: 'bits'}, `Camera angle: ${s.Angle}. Repeat it to add more nights.`),
        s.Scales && h('div', {className: 'warn'}, `Taken at ${s.Scales}. Process each one separately, with its own flats.`)),
      (s.Filters || []).map(f => h('div', {className: 'row'}, h('span', {}, f.Name), h('div', {className: 'bar'}, h('i', {style: `width:${f.Fraction * 100}%`})), h('span', {}, f.Time), h('small', {}, f.How)))]),
      (o.Renamed || []).map(r => h('p', {className: 'warn'}, `${r} are the same filter with two names. PixInsight groups by name, so put them together there.`))),
    notesOf(o),
    h('section', {}, h('h2', {}, 'Nights'), (o.NoFlats || []).map(n => h('div', {className: 'warn'}, 'No flats: ' + tidy(n))),
      (o.EachNight || []).filter(n => n.Turned).map(n => h('div', {className: 'warn'}, `${tidy(n.When)}: the camera was ${n.Turned}° away from the other nights, so the corners do not match.`)),
      o.Foldered > 1 && h('p', {className: 'bits'}, 'In PixInsight, add Night to the grouping keywords of WBPP, so that each night uses its own flats.'),
      (o.Mixed || []).map(m => h('div', {className: 'warn'}, `WBPP takes ${m} as the same night. Process them separately.`)),
      (o.EachNight || []).map(n => {
        const photos = h('div', {className: 'photos'});
        return h('details', {className: 'night', ontoggle: e => { if (e.target.open && !photos.childElementCount) nightPhotos(n, photos); }},
          h('summary', {}, h('span', {}, tidy(n.When)), h('span', {className: 'bits'}, n.Filters?.map(f => f.Name).join(', ')), h('span', {}, n.Hours)),
          h('dl', {}, n.Place && [h('dt', {}, 'With'), h('dd', {}, n.Place)],
            n.From && [h('dt', {}, 'From'), h('dd', {}, `${n.From} to ${n.To}`)],
            n.Size && [h('dt', {}, 'Size'), h('dd', {}, n.Size)],
            n.Angle && [h('dt', {}, 'Camera angle'), h('dd', {}, n.Angle)],
            (n.Filters || []).map(f => [h('dt', {}, f.Name), h('dd', {}, f.How)])),
          photos,
          n.Folder && h('button', {className: 'link', onclick: () => open(n.Folder)}, n.Logs ? `Open folder, with ${plural(n.Logs, 'log')}` : 'Open folder'));
      })));
  if (finals.length || quick) choose(finals[0] || quick.Picture || quick);
  $('back').focus({preventScroll: true});
}

// ---- The checkup: what to look at before the next night

let checkup = null, checkupTrouble = null, settingsKept = false;
async function recheck() {
  try { if (!settingsKept) { settingsKept = true; await go('KeepSettings'); } checkup = await go('Checkup'); checkupTrouble = null; } catch (e) { checkupTrouble = e; }
  const due = checkup?.Fix?.length || 0;
  $('due').hidden = !due; $('due').textContent = due; $('due').setAttribute('aria-label', `, ${due} to look at`);
}
async function checkupView() {
  view = 'checkup'; opened = null; current('K'); footer();
  if (checkup) drawCheckup(); else { show(h('h1', {}, 'Checkup'), loadingBar(), h('div', {className: 'sub'}, 'Looking at your equipment…')); main.setAttribute('aria-busy', 'true'); }
  const before = JSON.stringify(checkup);
  try { kept ? await recheck() : await collect(); } catch (e) { checkupTrouble = e; }
  if (view != 'checkup') return;
  if (checkup && (JSON.stringify(checkup) != before || main.hasAttribute('aria-busy'))) drawCheckup();
  if (checkupTrouble) { if (!checkup) show(h('h1', {}, 'Checkup'), h('button', {className: 'act lead', onclick: checkupView}, 'Try again')); fail(checkupTrouble); }
}
const mark = kind => svg('0 0 18 18', 'mark ' + kind, ...(kind == 'ok' ? [['path', {d: 'M4 9.5l3.4 3.4L14 5.8'}]] : kind == 'fix' ? [['path', {d: 'M9 2.5L16.5 15.5H1.5Z'}], ['path', {d: 'M9 7.5v3.6M9 13.2v.1'}]] : [['circle', {cx: 9, cy: 9, r: 3}]]));
async function change(job, focus) {
  try { await job(); } catch (e) { return fail(e); }
  await recheck();
  if (view == 'checkup') { drawCheckup(); (main.querySelector(focus) || main.querySelector('summary'))?.focus(); }
}
function drawCheckup() {
  const c = checkup, scroll = main.scrollTop, open = new Set([...main.querySelectorAll('details[open]')].map(d => d.dataset.key)), on = document.activeElement?.closest('details')?.dataset.key;
  const row = (kind, key, title, value, ...inside) => h('details', {className: 'item', 'data-key': key, open: open.has(key)},
    h('summary', {}, mark(kind), h('b', {}, title), h('span', {className: 'value'}, value)), h('div', {className: 'more'}, inside));
  const where = text => h('p', {className: 'bits'}, 'In N.I.N.A.: ', h('b', {}, text));
  const one = (kind, hidden) => k => {
    const copy = k.Copy && h('button', {className: 'link', onclick: async () => { copy.textContent = await go('Copy', k.Copy) ? 'Copied' : 'It could not be copied'; }}, `Copy ${k.Copy}`);
    return row(kind, k.Key, k.Title, k.Want ? [k.Now, h('i', {'aria-label': 'to'}, ' → '), h('b', {}, k.Want)] : k.Now, h('p', {}, k.Why), k.Where && where(k.Where),
      k.In?.length > 0 && h('p', {className: 'bits'}, `Only in ${k.In.join(', ')}`),
      h('div', {className: 'acts'}, k.Open && h('button', {className: 'link', onclick: spareView}, 'Open the copy'), copy, h('button', {className: 'link', onclick: () => change(() => go('Ignore', k.Key, !hidden), 'summary')}, hidden ? 'Show it again' : 'Do not show it again')));
  };
  const group = (title, rows) => rows.length > 0 && h('section', {}, title && h('h2', {}, title), h('div', {className: 'items'}, rows));
  const folded = (key, title, ...rows) => h('details', {className: 'fold', 'data-key': key, open: open.has(key)}, h('summary', {}, title), rows);
  const now = new Date(), today = [now.getFullYear(), String(now.getMonth() + 1).padStart(2, '0'), String(now.getDate()).padStart(2, '0')].join('-');
  const fix = c.Fix || [], nights = c.Nights || [], better = c.Better || [], mine = c.Installed || [], odd = mine.filter(p => p.Note).length, undated = c.Care.filter(k => !k.Last && !k.From).length;
  show(h('h1', {}, fix.length + nights.length ? `${plural(fix.length + nights.length, 'thing')} to look at` : 'All is in order'),
    h('div', {className: 'sub'}, c.NINA ? `N.I.N.A.: ${plural((c.Profiles || []).length, 'profile')}, ${plural(mine.length, 'plugin')}` : 'N.I.N.A. is not on this computer. Open this where it is, and its settings are checked too.'),
    c.Problem && h('p', {className: 'warn'}, c.Problem),
    group('', fix.map(one('fix'))), group('From the logs of your last nights', nights.map(one('fix'))), group('Could be better', better.map(one('tip'))),
    c.Logs?.length > 0 && folded('logs', c.Logs.length > 1 ? `Your last ${c.Logs.length} nights, by their logs` : 'Your last night, by its logs', h('table', {className: 'logs'}, h('thead', {}, h('tr', {}, ['Night', 'Object', 'Guiding', 'Light'].map(t => h('th', {scope: 'col'}, t)))),
      h('tbody', {}, c.Logs.map(n => h('tr', {}, h('td', {}, tidy(n.When)), h('td', {}, tidy(n.Objects)), h('td', {}, n.Guide || '–'), h('td', {}, n.Used || '–')))))),
    folded('care', 'Care of your equipment' + (undated ? `, ${undated} without a date` : ''), h('ul', {className: 'care'}, c.Care.map(k => h('li', {id: 'care-' + k.ID}, mark(k.Last ? 'ok' : 'tip'),
      h('div', {}, h('b', {}, k.Title), h('div', {className: 'bits'}, k.When)), h('span', {className: 'value'}, k.Ago || (k.From ? 'Not yet' : 'No date yet'), k.From && k.Last && h('div', {}, k.From)),
      k.Open ? h('button', {className: 'link', onclick: spareView}, 'Open') : k.ID == 'settings' ? h('span') : k.Ago == 'Today' && !k.From ? h('button', {className: 'link', onclick: () => change(() => go('Done', k.ID, ''), `#care-${k.ID} button`)}, 'Undo') : h('button', {className: 'link', onclick: () => change(() => go('Done', k.ID, today), `#care-${k.ID} button`)}, 'Done today'))))),
    mine.length > 0 && folded('mine', `Your plugins (${mine.length})` + (odd ? `, ${odd} to look at` : ''), h('div', {className: 'items'}, [...mine].sort((a, b) => !a.Note - !b.Note).map(p =>
      row(p.Note ? 'tip' : 'ok', 'plugin ' + p.Name, p.Name, p.Note, h('p', {}, p.What || 'N.I.N.A. did not publish it, so nothing is known of it.'), p.Updated && h('p', {className: 'bits'}, `Last version: ${p.Updated}`))))),
    c.Plugins?.length > 0 && folded('others', `Plugins that could help (${c.Plugins.length})`, h('dl', {className: 'more'}, c.Plugins.map(p => [h('dt', {}, p.Title), h('dd', {className: 'bits'}, p.Why)])), where('Plugins › Available')),
    c.Fine?.length > 0 && folded('fine', `In order (${c.Fine.length})`, h('p', {}, c.Fine.join(', '))),
    c.Ignored?.length > 0 && folded('ignored', `Not shown (${c.Ignored.length})`, h('div', {className: 'items'}, c.Ignored.map(one('tip', true)))));
  main.scrollTop = scroll;
  if (on) [...main.querySelectorAll('details')].find(d => d.dataset.key == on)?.querySelector('summary').focus({preventScroll: true});
}

// ---- The second copy, on another drive

async function spareView() {
  view = 'spare'; opened = null; current('K'); footer();
  const title = h('h1', {}, 'Second copy of your photos');
  show(title, loadingBar(), h('div', {className: 'sub'}, 'Comparing with the other drive…')); main.setAttribute('aria-busy', 'true');
  let s;
  try { s = await go('Spare'); } catch (e) { if (view == 'spare') { show(title); fail(e); } return; }
  if (view != 'spare') return;
  const choose = async () => { try { const dir = await go('Choose', 'spare', 'Folder on another drive'); if (dir) { await go('UseSpare', dir); spareView(); } } catch (e) { fail(e); } };
  if (!s.Folder) {
    return show(title, h('div', {className: 'sub'}, s.Ago ? `Last made: ${s.Ago.toLowerCase()}. Connect its drive, or choose another.` : 'If this drive fails, the other one still has everything.'),
      h('button', {className: 'empty half', id: 'choose', onclick: choose}, dipper(), h('b', {}, 'Choose a folder on another drive'), h('span', {}, 'Nothing is copied until you confirm.')));
  }
  show(title, h('div', {className: 'sub'}, s.Files ? `${plural(s.Files, 'file')} to copy, ${s.Size}` : 'It has everything'),
    h('dl', {className: 'pair'}, h('dt', {}, 'From'), h('dd', {}, s.From), h('dt', {}, 'To'), h('dd', {}, s.Folder)),
    h('p', {className: 'bits'}, 'Photos, videos, bias, darks, finished pictures and notes. Nothing is deleted or replaced on either drive.'),
    h('button', {className: 'link lead', onclick: choose}, 'Choose another folder'),
    s.Ago && h('section', {}, h('h2', {}, 'Is the copy still good?'), h('p', {}, 'This reads both drives whole and compares them. You can stop it and go on another day.'), h('button', {className: 'act', id: 'verify', onclick: verifySpare}, 'Check the copy')));
  const button = h('button', {className: 'act main', id: 'copy', disabled: !!s.Missing, onclick: () => s.Files ? copySpare() : checkupView()}, s.Files ? `Copy ${s.Size}` : 'Done');
  footer(h('div', {className: 'line'}, h('p', {className: s.Missing ? 'warn' : ''}, s.Missing ? `Not enough space: ${s.Missing} are missing on that drive.` : s.Files ? 'Each copy is read back and compared.' : ''), button));
}
// longJob shows the progress of something with both drives, and returns how it ended.
async function longJob(name, label) {
  setMoving(true);
  main.querySelectorAll('button').forEach(e => { e.disabled = true; });
  const stop = h('button', {className: 'act', id: 'stop', onclick: () => { stop.disabled = true; stop.textContent = 'Stopping after this file'; go('StopSpare'); }}, 'Stop');
  footer(h('div', {className: 'prog', role: 'progressbar', 'aria-label': label, 'aria-valuemin': 0, 'aria-valuemax': 100, id: 'bar'}, h('i')),
    h('div', {className: 'nums'}, h('span', {id: 'now'}, 'Starting'), h('span', {id: 'left', className: 'bits'}, 'Keep both drives connected'), stop));
  say(label + ' started');
  let r = null, problems;
  try { r = await go(name); problems = r.Problems || []; } catch (e) { problems = [String(e?.message ?? e)]; }
  setMoving(false); footer();
  return [r, problems];
}
function ended(title, text, problems, hint, ok) {
  say(title);
  show(h('h1', {}, title), text && h('div', {className: 'sub'}, text), problems.length > 0 && h('div', {className: 'list warn', id: 'problems'}, problems.map(p => h('div', {}, p))));
  footer(h('div', {className: 'line'}, h('p', {}, ok ? '' : hint), h('button', {className: 'act main', id: 'end', onclick: ok ? checkupView : spareView}, ok ? 'Done' : 'Back')));
  main.focus();
}
async function copySpare() {
  const [r, problems] = await longJob('CopySpare', 'Copy'), ok = !problems.length && !r.Stopped;
  ended(ok ? 'The second copy is ready' : r?.Stopped ? 'Stopped. What was copied stays' : 'The second copy is not complete', r && `${plural(r.Files, 'file')} copied`, problems, 'Copying again goes on with what is missing.', ok);
}
async function verifySpare() {
  const [r, problems] = await longJob('VerifySpare', 'Check'), ok = !problems.length && !r.Stopped;
  const text = r && listed([`${plural(r.Files + r.Before, 'file')} ${r.Files + r.Before == 1 ? 'is' : 'are'} the same on both drives`, r.Missing > 0 && `${plural(r.Missing, 'file')} without a copy yet`]);
  ended(ok ? 'The second copy is good' : problems.length ? 'Something is not right' : 'Stopped', text, problems, problems.length ? 'Nothing was changed on either drive.' : 'The next check goes on from here.', ok);
}
Events.On('spare', e => {
  const s = payload(e), bar = $('bar');
  if (!bar) return;
  bar.firstChild.style.transform = `scaleX(${s.Fraction})`; bar.setAttribute('aria-valuenow', Math.round(s.Fraction * 100));
  $('now').textContent = `${Math.round(s.Fraction * 100)}%`; $('left').textContent = s.Text;
});

function current(tab) { for (const t of 'TCK') $('tab' + t).setAttribute('aria-current', t == tab ? 'page' : 'false'); }
$('tabT').onclick = () => { if (!moving && view != 'library') transferView(); };
$('tabC').onclick = () => { if (!moving && view != 'library') collectionView(); };
$('tabK').onclick = () => { if (!moving && view != 'library') checkupView(); };
$('root').onclick = () => { if (!moving) libraryView(); };
Events.On('dropped', e => {
  const paths = payload(e);
  if (moving || !paths?.length) return;
  if (view == 'spare') return go('UseSpare', paths[0]).then(spareView, fail);
  view == 'library' ? library(paths[0], false) : read(paths);
});
// goBack goes from a photo to its object, and from an object to the list.
function goBack() {
  if (dialog.open) return false;
  if ($('keys').open) { $('keys').close(); return true; }
  if ($('viewer').open) $('viewer').close();
  else if (view == 'spare' && !moving) checkupView();
  else if (opened) objectsView(opened.Name);
  else return false;
  return true;
}
// Everything can be done without a mouse. Tab goes to every button, and these
// are shorter.
const mac = /Mac/.test(navigator.platform), ctrl = mac ? '⌘' : 'Ctrl';
function showKeys() {
  const row = (what, ...keys) => [h('dt', {}, keys.map((k, i) => [i ? ' ' : '', h('kbd', {}, k)])), h('dd', {}, what)];
  const close = h('button', {className: 'act main', onclick: () => $('keys').close()}, 'Close');
  $('keys').replaceChildren(h('h2', {id: 'keysTitle'}, 'Keys'), h('dl', {},
    row('Transfer, Collection or Checkup', `${ctrl} 1`, `${ctrl} 2`, `${ctrl} 3`), row('Choose the folder with your photos', `${ctrl} O`), row('The main button, such as Transfer', `${ctrl} Enter`),
    row('Move in a list or between photos', '↑', '↓', '←', '→'), row('Check or uncheck an object', 'Space'), row('Open', 'Enter', '→'),
    row('Go back', 'Esc', mac ? 'Delete' : 'Backspace', '←'), row('Go to the next button', 'Tab'), row('This list', '?')), h('div', {className: 'line'}, h('span'), close));
  const from = document.activeElement;
  $('keys').onclose = () => { if (from != document.body) from.focus(); };
  $('keys').showModal(); close.focus();
}
$('help').onclick = showKeys;
// step moves the focus in a list that goes down.
function step(list, on, key) {
  const at = list.indexOf(on), to = key == 'ArrowDown' ? list[at + 1] : key == 'ArrowUp' && at > 0 ? list[at - 1] : null;
  to?.focus();
  return !!to;
}
// beside is where an arrow goes from one of several things in rows.
function beside(list, at, key) {
  const top = list[0].offsetTop, wide = list.findIndex(x => x.offsetTop != top), row = wide < 0 ? list.length : wide;
  return list[at + {ArrowLeft: -1, ArrowRight: 1, ArrowUp: -row, ArrowDown: row}[key]];
}
addEventListener('mouseup', e => { if (e.button == 3 && goBack()) e.preventDefault(); }); // the back button of a mouse
addEventListener('keydown', e => {
  const on = document.activeElement, writing = on.matches('input:not([type=checkbox]), textarea, select');
  const plain = !(e.metaKey || e.ctrlKey || e.altKey || e.shiftKey), photos = $('viewer').open;
  if (e.key == 'Tab' && on == document.body && !dialog.open && !photos && !$('keys').open) { // the button in use is gone
    const first = main.querySelector('button:not(:disabled), input:not(:disabled), select') || $('tabT');
    e.preventDefault(); return first.focus();
  }
  if (e.key == 'Escape') {
    e.preventDefault(); // or macOS sends it again without end
    if (e.repeat) return;
    if (dialog.open) return dialog.oncancel?.(e);
    return writing ? on.blur() : goBack(); // leaving the field saves it
  }
  if ((e.metaKey || e.ctrlKey) && e.key == 'Enter') {
    const button = (dialog.open ? dialog : foot).querySelector('.main');
    if (!$('keys').open && !photos && button && !e.repeat) { e.preventDefault(); button.click(); }
    return;
  }
  if (e.key == '?' && !writing && !dialog.open && !photos && !$('keys').open) { e.preventDefault(); return showKeys(); }
  if ($('keys').open && e.key != 'Backspace') return;
  if ((e.metaKey || e.ctrlKey) && '123'.includes(e.key) && !dialog.open && !photos) { e.preventDefault(); return $('tab' + 'TCK'[e.key - 1]).click(); }
  if (dialog.open && plain && !writing && /^Arrow(Up|Down)$/.test(e.key)) { if (step([...dialog.querySelectorAll('.choices input, button.choice')], on, e.key)) e.preventDefault(); return; }
  if (view == 'transfer' && !dialog.open && plain && !writing && /^Arrow(Up|Down)$/.test(e.key)) { if (step([...main.querySelectorAll('.obj input:not(:disabled)')], on, e.key)) e.preventDefault(); return; }
  if (e.metaKey && e.key == '[' || e.altKey && e.key == 'ArrowLeft' && !writing || e.key == 'Backspace' && plain && !writing) { if (goBack()) e.preventDefault(); return; }
  if (e.key.startsWith('Arrow') && plain && !writing && !dialog.open && view == 'checkup') {
    const row = on.closest('summary')?.parentElement;
    if (row && (e.key == 'ArrowLeft' || e.key == 'ArrowRight')) { e.preventDefault(); row.open = e.key == 'ArrowRight'; }
    else if (step([...main.querySelectorAll('summary, .care button')].filter(s => s.checkVisibility()), on, e.key)) e.preventDefault();
    return;
  }
  if (e.key.startsWith('Arrow') && plain && !writing && !photos && !dialog.open && view == 'collection') {
    const group = on.closest('.grid, .others, .kinds');
    if (group) {
      const list = [...group.querySelectorAll('button')], to = beside(list, list.indexOf(on), e.key);
      if (to) { e.preventDefault(); to.focus(); }
    } else if (opened && on.matches('.night summary') && (e.key != 'ArrowLeft' || on.parentElement.open)) {
      const night = on.parentElement;
      if (e.key == 'ArrowLeft' || e.key == 'ArrowRight') { e.preventDefault(); night.open = e.key == 'ArrowRight'; }
      else if (step([...main.querySelectorAll('.night summary')], on, e.key)) e.preventDefault();
    } else if (opened) { if (e.key == 'ArrowLeft') { e.preventDefault(); goBack(); } }
    else {
      const cards = [...main.querySelectorAll('.card:not(.ghost)')], at = cards.indexOf(on);
      if (!cards.length) return;
      if (e.key == 'ArrowRight' && at >= 0) { e.preventDefault(); return on.click(); }
      if (step(cards, on, e.key)) e.preventDefault();
    }
    return;
  }
  if ((e.metaKey || e.ctrlKey) && e.key == 'o') { e.preventDefault(); view == 'library' ? chooseLibrary() : choosePhotos(); } });

async function start() {
  try {
    opening = go('Open').then(setHome);
    await task('Looking for your objects…', () => opening, true);
    if (!home.Root) return libraryView();
    await read([], true);
    if (!moving) collect().catch(() => {}); // ready for when it is opened, where it says what failed
  } catch (e) { libraryView(); fail(e); }
}
start();
