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
const payload = e => e.data;
// tidy writes the names of folders as they are said.
const tidy = s => s.replace(/Night_\d+ (\w+ \d+), (\d+ to \d+)/g, '$2 $1').replaceAll('_', ' ');

// view is what is on screen: library, transfer or collection.
let view = '', home = {}, review = null, off = new Set(), busy = false;

const say = text => { $('live').textContent = text; };
const show = (...kids) => { main.replaceChildren(...kids.flat(9).filter(x => x)); main.scrollTop = 0; };
const footer = (...kids) => { foot.hidden = !kids.length; foot.replaceChildren(...kids); };
function fail(e) {
  main.querySelector('.err')?.remove();
  main.prepend(h('div', {className: 'err', role: 'alert'}, String(e?.message ?? e)));
  main.scrollTop = 0;
}

// work runs one thing at a time. If it takes long, it says so.
async function work(text, job) {
  if (busy) return;
  busy = true;
  const slow = setTimeout(() => {
    footer(); main.setAttribute('aria-busy', 'true'); say(text);
    show(h('h1', {}, text), h('div', {className: 'sub', id: 'reading'}, 'Nothing is moved while reading.'));
  }, 200);
  try { return await job(); } finally { clearTimeout(slow); main.removeAttribute('aria-busy'); busy = false; }
}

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
  if (busy) return;
  try { const dir = await go('Choose', 'library', 'Folder of your objects'); if (dir) await library(dir, false); } catch (e) { fail(e); }
}
async function library(dir, create) {
  try {
    const found = await work('Looking for your objects…', () => go('UseLibrary', dir, create));
    if (!found) return;
    if (!found.Root) return libraryView(found.Searched);
    setHome(found); review = null; await read([]);
  } catch (e) { libraryView(); fail(e); }
}

// ---- The photos

async function load(text, job) {
  try {
    const r = await work(text, job);
    if (!r) return;
    review = r; off.clear(); transferView();
  } catch (e) {
    transferView(); fail(e);
    if (!review) footer(h('div', {className: 'line'}, h('p', {}, 'Nothing was moved.'), h('button', {className: 'act main', id: 'retry', onclick: start}, 'Try again')));
  }
}
const read = paths => load('Reading your photos…', () => go('Read', paths));
async function choosePhotos() {
  if (busy) return;
  try { const dir = await go('Choose', 'photos', 'Folder with your photos'); if (dir) await read([dir]); } catch (e) { fail(e); }
}
async function chooseLogs() {
  if (busy) return;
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
  view = 'transfer'; current('T');
  if (!review?.Objects?.length) {
    footer();
    return show(h('h1', {className: 'sr'}, 'Transfer'), remarks(), review?.Others?.length ? h('div', {className: 'sub'}, 'Used before:', places()) : null,
      h('button', {className: 'empty' + (review?.Remarks?.length || review?.Others?.length ? ' half' : ''), id: 'choose', onclick: choosePhotos}, dipper(), h('b', {}, 'Drag your photos folder here, or click'), h('span', {}, 'The one written by N.I.N.A. or ASIAIR. Nothing moves until you confirm.')));
  }
  const rows = review.Objects.map((o, i) => h('li', lights(i), h('div', {className: 'obj'},
    h('input', {type: 'checkbox', id: 'o' + i, checked: !o.Left && !off.has(i), disabled: o.Left, onchange: e => { e.target.checked ? off.delete(i) : off.add(i); ready(); }}),
    h('label', {className: 'what', htmlFor: 'o' + i}, h('span', {className: 'name'}, h('span', {className: 'num ' + color(i)}, String(i + 1)), tidy(o.Title)),
      o.Gear && h('div', {className: 'bits'}, o.Gear),
      (o.Filters || []).map(f => h('div', {className: 'bits'}, `${f.Name}, ${plural(f.Count, 'photo')}`)),
      (o.Warnings || []).map(w => h('div', {className: 'warn'}, w.replace('NO FLATS for:', 'No flats for'))),
      h('div', {className: 'bits'}, o.Left ? 'Left for later. It stays in the source' : o.Before ? `You already have ${o.Before}` : 'First time you capture it')),
    h('div', {className: 'time', id: 's' + i}, o.Left ? '' : [o.Hours, h('small', {}, plural(o.Lights, 'light'))]))));
  const nights = review.Nights.length > 1 && h('select', {'aria-label': 'Night', id: 'nights', onchange: e => load('Reading that night…', () => go('Look', +e.target.value))},
    review.Nights.map((n, i) => h('option', {value: i, selected: i == review.Current}, n)));
  const shared = Math.max(...review.Objects.map(o => o.Flats + o.Logs));
  const places2 = places();
  show(h('div', {className: 'top'}, h('h1', {}, 'Night of ' + review.Night), h('button', {className: 'zone', id: 'other', onclick: choosePhotos}, h('b', {}, 'Use another folder'), h('span', {}, 'Drag it here or click'))),
    h('div', {className: 'sub'}, `${review.Size} to transfer`, nights, places2),
    remarks(), strip(), h('ul', {}, rows),
    shared > 0 && h('p', {className: 'note', ...lights(-1)}, h('span', {className: 'key flat'}), `${plural(shared, 'flat and log file')} ${shared == 1 ? 'is' : 'are'} copied with each object that uses ${shared == 1 ? 'it' : 'them'}.`),
    review.Answered && h('button', {className: 'link lead', id: 'again', onclick: () => load('Reading your photos…', () => go('AskAgain', review.Current))}, 'Change my answers'),
    h('details', {}, h('summary', {}, 'Details'), h('p', {}, 'From: ' + review.Sources.join(' + ')),
      h('p', {}, 'Logs: ' + (review.Logs || 'none found'), ' ', h('button', {className: 'link', onclick: chooseLogs}, 'Choose the logs folder')),
      review.Objects.filter(o => !o.Left).map((o, i) => [h('p', {}, `${o.Title}, to: ${o.To}`), (o.Notes || []).map(n => h('p', {}, n))])));
  ready();
}
const chosen = () => review.Objects.map((o, i) => i).filter(i => !off.has(i) && !review.Objects[i].Left);

let asking = 0;
async function ready() {
  const ids = chosen(), turn = ++asking;
  const button = h('button', {className: 'act main', id: 'run', disabled: true, onclick: run}, ids.length ? `Transfer ${plural(ids.length, 'object')}` : 'Choose an object');
  const note = h('p', {}, 'Each original is removed only after its copy is checked.');
  footer(h('div', {className: 'line'}, note, button));
  if (!ids.length) return;
  try {
    const missing = await go('Missing', ids);
    if (turn != asking) return;
    if (missing) { note.className = 'warn'; note.textContent = `Not enough space: ${missing} are missing on the destination drive.`; } else button.disabled = false;
  } catch (e) { if (turn == asking) fail(e); }
}

// ---- Moving

async function run() {
  if (busy) return;
  const ids = chosen();
  busy = true;
  main.querySelectorAll('input,select,button').forEach(e => { e.disabled = true; });
  ids.forEach(i => $('s' + i).replaceChildren('Waiting'));
  footer(h('div', {className: 'prog', role: 'progressbar', 'aria-label': 'Transfer', 'aria-valuemin': 0, 'aria-valuemax': 100, id: 'bar'}, h('i')),
    h('div', {className: 'nums'}, h('span', {id: 'now'}, 'Starting'), h('span', {id: 'left', className: 'bits'}, 'Keep the drive connected')));
  say('Transfer started');
  try { const r = await go('Transfer', ids); busy = false; r.OK ? done(r) : stopped(r.Problems || [], r.Left); } catch (e) { busy = false; stopped([String(e?.message ?? e)], null); }
}
Events.On('step', e => {
  const s = payload(e), bar = $('bar'), cell = $('s' + s.Object);
  if (!bar) return;
  bar.firstChild.style.transform = `scaleX(${s.Fraction})`; bar.setAttribute('aria-valuenow', Math.round(s.Fraction * 100));
  $('now').textContent = `${Math.round(s.Fraction * 100)}%`;
  if (s.Text) $('left').textContent = `${tidy(review.Objects[s.Object].Title)}: ${s.Text}`;
  if (s.Done) { cell.replaceChildren(check(), 'Done'); cell.classList.add('good'); } else cell.textContent = 'Moving';
});
Events.On('reading', e => { const line = $('reading'); if (line) line.textContent = payload(e); });
Events.On('busy', () => { const text = 'The window can close when this finishes'; if ($('now')) $('now').textContent = text; say(text); });

function done(r) {
  say('Transfer finished');
  review = null;
  show(h('h1', {}, 'Done. Your photos are in place'), h('div', {className: 'sub'}, `${plural(r.Files, 'file')} in ${plural(r.Arrived.length, 'object')}`),
    h('ul', {}, r.Arrived.map(a => h('li', {}, h('div', {className: 'obj'}, check(), h('div', {}, h('div', {className: 'name'}, tidy(a.Title)), a.Total && h('div', {className: 'bits'}, 'You now have ' + a.Total)))))),
    r.Problems?.length && h('div', {className: 'list warn'}, r.Problems.map(p => h('div', {}, p))),
    r.Left > 0 && h('p', {className: 'note'}, `${plural(r.Left, 'light')} ${r.Left == 1 ? 'is' : 'are'} still in the source.`));
  footer(h('div', {className: 'line'}, h('p', {}, 'You can eject the drive from your computer.'), h('div', {className: 'acts'},
    h('button', {className: 'act', onclick: () => go('Show', r.Folder).catch(fail)}, 'Open folder'),
    r.Left > 0 && h('button', {className: 'act', onclick: () => go('Quit')}, 'Close'),
    h('button', {className: 'act main', id: 'end', onclick: () => r.Left ? load('Reading your photos…', () => go('Look', 0)) : go('Quit')}, r.Left ? 'See the rest' : 'Close'))));
  main.focus();
}
const isPath = s => /^(\/|[A-Za-z]:|\\\\)/.test(s);
function stopped(problems, left) {
  say('The transfer stopped');
  review = null;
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

// ---- The collection

async function collectionView() {
  try {
    const c = await work('Reading your collection…', () => go('Collection'));
    if (!c) return;
    view = 'collection'; current('C'); footer();
    if (!c.Objects?.length) return show(h('h1', {}, 'Nothing here yet'), h('p', {className: 'lead'}, 'Your objects appear here after the first transfer.'));
    show(h('h1', {}, `${c.Hours} of light`), h('div', {className: 'sub'}, `${plural(c.Objects.length, 'object')}, ${plural(c.Lights, 'light')}`),
      c.Unreadable > 0 && h('p', {className: 'warn'}, `${plural(c.Unreadable, 'photo')} could not be read and ${c.Unreadable == 1 ? 'is' : 'are'} not in the totals.`),
      h('div', {className: 'col'}, c.Objects.map(o => h('section', {}, h('h2', {}, tidy(o.Name)), h('div', {className: 'bits'}, `${o.Hours} in ${plural(o.Nights, 'night')}. Last: ${tidy(o.Last)}`),
        (o.Setups || []).map(s => [s.Gear && h('div', {className: 'gear'}, s.Gear, s.Guide && h('span', {className: 'bits'}, `, guided with ${s.Guide}`)),
          (s.Filters || []).map(f => h('div', {className: 'row'}, h('span', {}, f.Name), h('div', {className: 'bar'}, h('i', {style: `width:${f.Fraction * 100}%`})), h('span', {}, f.Time), h('small', {}, f.How)))]),
        (o.NoFlats || []).map(n => h('div', {className: 'warn'}, 'No flats: ' + tidy(n))),
        h('details', {}, h('summary', {}, 'Each night'), h('dl', {}, (o.EachNight || []).map(n => [h('dt', {}, tidy(n.When)), h('dd', {}, n.What)])),
          o.Rejected > 0 && h('p', {}, `${plural(o.Rejected, 'rejected light')}, not counted in the hours.`))))));
  } catch (e) { fail(e); }
}

function current(tab) { for (const t of 'TC') $('tab' + t).setAttribute('aria-current', t == tab ? 'page' : 'false'); }
$('tabT').onclick = () => { if (!busy && view != 'library') transferView(); };
$('tabC').onclick = () => { if (!busy && view != 'library') collectionView(); };
$('root').onclick = () => { if (!busy) libraryView(); };
Events.On('dropped', e => {
  const paths = payload(e);
  if (busy || !paths?.length) return;
  view == 'library' ? library(paths[0], false) : read(paths);
});
addEventListener('keydown', e => { if ((e.metaKey || e.ctrlKey) && e.key == 'o') { e.preventDefault(); view == 'library' ? chooseLibrary() : choosePhotos(); } });

async function start() {
  try {
    const found = await work('Looking for your objects…', () => go('Open'));
    if (!found) return;
    setHome(found);
    if (!home.Root) return libraryView();
    await read([]);
  } catch (e) { libraryView(); fail(e); }
}
start();
