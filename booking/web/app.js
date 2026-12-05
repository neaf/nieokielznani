(() => {
  const $ = (id) => document.getElementById(id);
  const MESSAGES = {
    slot_unavailable: 'Ten termin został właśnie zajęty. Wybierz inny.',
    bad_email: 'Podaj poprawny adres email.',
    bad_name: 'Podaj imię i nazwisko.',
    rate_limited: 'Za dużo prób. Spróbuj za godzinę albo napisz na kontakt@nieokielznani.pl.',
    calendar_unavailable: 'Kalendarz chwilowo nie odpowiada. Spróbuj za chwilę.',
  };

  let tz = 'Europe/Warsaw';
  let byDate = {}; // 'YYYY-MM-DD' -> [iso, ...]
  let months = []; // 'YYYY-MM' that have at least one slot
  let view = null; // month shown
  let pickedDate = null;
  let chosen = null;

  const fmt = (iso, opts) => new Intl.DateTimeFormat('pl-PL', { timeZone: tz, ...opts }).format(new Date(iso));
  const dayText = (iso) => fmt(iso, { weekday: 'long', day: 'numeric', month: 'long' });
  const whenText = (iso) => dayText(iso) + ', ' + fmt(iso, { hour: '2-digit', minute: '2-digit' });

  function setCaption(text) {
    $('caption').textContent = text;
  }

  async function loadSlots() {
    let data;
    try {
      const res = await fetch('/api/slots');
      if (!res.ok) throw new Error(res.status);
      data = await res.json();
    } catch {
      $('status').textContent = 'Nie udało się załadować terminów. Odśwież stronę albo napisz na kontakt@nieokielznani.pl.';
      return false;
    }
    tz = data.tz;
    byDate = {};
    data.days.forEach((d) => (byDate[d.date] = d.slots));
    months = [...new Set(data.days.map((d) => d.date.slice(0, 7)))];
    if (!months.length) {
      $('status').textContent = 'Brak wolnych terminów. Napisz na kontakt@nieokielznani.pl.';
      return false;
    }
    view = months[0];
    $('calendar').hidden = false;
    renderMonth();
    return true;
  }

  function renderMonth() {
    const [y, m] = view.split('-').map(Number);
    const first = new Date(Date.UTC(y, m - 1, 1));
    $('month').textContent = new Intl.DateTimeFormat('pl-PL', { timeZone: 'UTC', month: 'long', year: 'numeric' }).format(first);
    const offset = (first.getUTCDay() + 6) % 7; // Monday first
    const count = new Date(Date.UTC(y, m, 0)).getUTCDate();
    const grid = $('grid');
    grid.replaceChildren();
    for (let i = 0; i < offset; i++) grid.append(document.createElement('span'));
    for (let d = 1; d <= count; d++) {
      const date = `${view}-${String(d).padStart(2, '0')}`;
      const slots = byDate[date];
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'day' + (slots ? ' open' : '');
      b.innerHTML = `<span>${d}</span>`;
      if (slots) {
        b.setAttribute('aria-pressed', String(date === pickedDate));
        b.setAttribute('aria-label', dayText(slots[0]));
        b.addEventListener('click', () => pickDay(date));
      } else {
        b.disabled = true;
        b.setAttribute('aria-hidden', 'true');
        b.tabIndex = -1;
      }
      grid.append(b);
    }
    const i = months.indexOf(view);
    $('prev').disabled = i <= 0;
    $('next').disabled = i >= months.length - 1;
  }

  $('prev').addEventListener('click', () => { view = months[months.indexOf(view) - 1]; renderMonth(); });
  $('next').addEventListener('click', () => { view = months[months.indexOf(view) + 1]; renderMonth(); });

  function pickDay(date) {
    pickedDate = date;
    chosen = null;
    renderMonth();
    $('form').hidden = true;
    setCaption(dayText(byDate[date][0]));
    const box = $('times');
    box.replaceChildren();
    byDate[date].forEach((iso) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'time';
      b.setAttribute('aria-pressed', 'false');
      b.textContent = fmt(iso, { hour: '2-digit', minute: '2-digit' });
      b.addEventListener('click', () => pickTime(iso, b));
      box.append(b);
    });
    $('times-wrap').hidden = false;
  }

  function pickTime(iso, btn) {
    $('times').querySelectorAll('.time').forEach((t) => t.setAttribute('aria-pressed', String(t === btn)));
    chosen = iso;
    setCaption(whenText(iso));
    $('error').hidden = true;
    $('form').hidden = false;
    $('form').scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }

  function showError(text) {
    $('error').textContent = text;
    $('error').hidden = false;
  }

  $('form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const f = e.target;
    const body = Object.fromEntries(new FormData(f));
    body.start = chosen;
    if (!body.name.trim()) return showError(MESSAGES.bad_name);
    if (!body.email || !f.email.checkValidity()) return showError(MESSAGES.bad_email);
    const submit = f.querySelector('button[type=submit]');
    submit.disabled = true;
    $('error').hidden = true;
    try {
      const res = await fetch('/api/book', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setCaption('Widzimy się ' + whenText(data.start));
        $('pick').hidden = $('form').hidden = true;
        $('done').hidden = false;
        window.scrollTo({ top: 0, behavior: 'smooth' });
        return;
      }
      if (data.error === 'slot_unavailable') {
        chosen = pickedDate = null;
        $('form').hidden = $('times-wrap').hidden = true;
        setCaption('Wybierz termin');
        await loadSlots();
        $('status').hidden = false;
        $('status').textContent = MESSAGES.slot_unavailable;
        return;
      }
      showError(MESSAGES[data.error] || 'Coś poszło nie tak. Spróbuj ponownie albo napisz na kontakt@nieokielznani.pl.');
    } catch {
      showError('Brak połączenia. Spróbuj ponownie.');
    } finally {
      submit.disabled = false;
    }
  });

  // The loading line stays visible until the first load finishes, then only carries messages.
  loadSlots().then((ok) => { if (ok) $('status').hidden = true; });
})();
