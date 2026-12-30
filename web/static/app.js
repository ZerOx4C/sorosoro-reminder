'use strict';

// サーバーが受け付けるアイコン画像の上限(internal/handler の maxIconSize と同じ値)。
const MAX_ICON_SIZE = 2 * 1024 * 1024;
// 上限を超える画像を縮小するときの、長辺の長さ。PNGにしても上限を超えない大きさにする。
const SHRUNK_ICON_SIDE = 512;

// 一覧で「そろそろ」に入れる、推奨実施日までの残りの日数の上限。周期がこの日数以下の項目は、当日から入れる。
const SOON_DAYS = 7;

const APP_NAME = document.title;

const screens = document.querySelectorAll('main > section');
const listScreen = document.getElementById('list-screen');
const list = document.getElementById('item-list');
const soonGroup = document.getElementById('soon-group');
const laterGroup = document.getElementById('later-group');
const listEmpty = document.getElementById('list-empty');
const listError = document.getElementById('list-error');
const detailScreen = document.getElementById('detail-screen');
const detailBack = document.getElementById('detail-back');
const detailEdit = document.getElementById('detail-edit');
const detailDone = document.getElementById('detail-done');
const detailError = document.getElementById('detail-error');
const detailIcon = document.getElementById('detail-icon');
const detailTitle = document.getElementById('detail-title');
const detailDescription = document.getElementById('detail-description');
const detailInterval = document.getElementById('detail-interval');
const detailRecommended = document.getElementById('detail-recommended');
const detailLastDone = document.getElementById('detail-last-done');
const detailWeekdays = document.getElementById('detail-weekdays');
const formScreen = document.getElementById('form-screen');
const form = document.getElementById('item-form');
const formBack = document.getElementById('form-back');
const formHeading = document.getElementById('form-heading');
const formIcon = document.getElementById('form-icon');
const addIcon = document.getElementById('add-icon');
const formError = document.getElementById('form-error');
const formLastDone = document.getElementById('form-last-done');
const submitButton = form.querySelector('button[type="submit"]');
const deleteButton = document.getElementById('form-delete');
const deleteDialog = document.getElementById('delete-dialog');
const deleteMessage = document.getElementById('delete-message');
const deleteCancel = document.getElementById('delete-cancel');
const deleteConfirm = document.getElementById('delete-confirm');
const messageScreen = document.getElementById('message-screen');
const message = document.getElementById('message');

// 読み込んだ項目(idがキー)。画面を切り替えた直後に、サーバーの応答を待たずに出すために使う。
const knownItems = new Map();
// 一覧を1度でも読み込んだか。falseの間、knownItemsには一部の項目しか入っていない。
let listLoaded = false;
// この画面を開いてから更新した項目の、更新の時刻(idがキー)。アイコンのURLに付ける。
const updatedAt = new Map();

// 画面を切り替えた回数。応答を待つ間に別の画面へ移ったことを見分ける。
let visit = 0;
// 今出している画面のパス。
let currentPath = null;
// 送っている間はtrue。
let sending = false;
// 登録・編集の画面で、送る先と、アイコンを選んでいないときに出すアイコンの元の項目。登録ではnull。
let editingItem = null;
// 今の詳細の画面で「やった」を押して作った記録のid。もう一度押すとこの記録だけを取り消す。無ければnull。
let completionId = null;

function showError(element, message) {
  element.textContent = message;
  element.hidden = message === '';
}

// request はAPIを呼び、応答のJSONを返す。本文の無い204ではnullを返す。失敗したら、画面に出すメッセージとHTTPのステータスを持つ例外を投げる。
async function request(url, options) {
  let response;
  try {
    response = await fetch(url, options);
  } catch {
    throw new Error('サーバーに接続できませんでした');
  }
  if (response.status === 204) return null;
  const body = await response.json().catch(() => null);
  if (!response.ok || body === null) {
    const error = new Error(body?.error ?? `サーバーでエラーが起きました(${response.status})`);
    error.status = response.status;
    throw error;
  }
  return body;
}

// loadImage はファイルを画像として読み込む。
function loadImage(file) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const image = new Image();
    image.onload = () => {
      URL.revokeObjectURL(url);
      resolve(image);
    };
    image.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error('アイコン画像を読み込めませんでした'));
    };
    image.src = url;
  });
}

// shrinkImage は画像を縮小する。JPEGはJPEGのまま、ほかは透過を残せるPNGにする。
async function shrinkImage(file) {
  const image = await loadImage(file);
  const scale = Math.min(1, SHRUNK_ICON_SIDE / Math.max(image.naturalWidth, image.naturalHeight));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(image.naturalWidth * scale));
  canvas.height = Math.max(1, Math.round(image.naturalHeight * scale));
  canvas.getContext('2d').drawImage(image, 0, 0, canvas.width, canvas.height);
  const type = file.type === 'image/jpeg' ? 'image/jpeg' : 'image/png';
  const blob = await new Promise((resolve) => canvas.toBlob(resolve, type, 0.9));
  if (blob === null) {
    throw new Error('アイコン画像を縮小できませんでした');
  }
  return blob;
}

function createImage(src) {
  const image = document.createElement('img');
  image.className = 'icon';
  image.src = src;
  image.alt = '';
  return image;
}

// createPlaceholder は、アイコンが無いときに代わりに出す枠を作る。
function createPlaceholder(text) {
  const placeholder = document.createElement('span');
  placeholder.className = 'icon icon-default';
  placeholder.setAttribute('aria-hidden', 'true');
  placeholder.textContent = text;
  return placeholder;
}

function createIcon(item) {
  if (item.icon_url === null) {
    // アイコンが無い項目は、タイトルの最初の1文字を出す。
    return createPlaceholder(Array.from(item.title)[0]);
  }
  // ページを読み直さない間、ブラウザは同じURLの画像をサーバーに確かめずに使い回す。差し替えが見えるように、更新した項目はURLを変える。
  const version = updatedAt.get(item.id);
  return createImage(version === undefined ? item.icon_url : `${item.icon_url}?v=${version}`);
}

// formatDate はサーバーの返す日付を曜日付きの文字列にする。日付はサーバーが決めたもので、端末の時刻帯でずれないようにUTCの日付として読み書きする。
function formatDate(date, options) {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString('ja-JP', {
    timeZone: 'UTC', month: 'numeric', day: 'numeric', weekday: 'short', ...options,
  });
}

// createRemaining は、推奨実施日までの残りか、過ぎた日数の表示を作る。日数はサーバーが日本時間の日付で数えたものを使う。
function createRemaining(item) {
  const days = item.days_until_recommended;
  const number = document.createElement('strong');
  number.textContent = days === 0 ? '今日' : Math.abs(days);
  const remaining = document.createElement('div');
  remaining.className = 'item-remaining';
  if (days < 0) {
    remaining.append(number, '日超過');
  } else if (days === 0) {
    remaining.append(number);
  } else {
    remaining.append('あと', number, '日');
  }
  return remaining;
}

// isSoon は一覧で「そろそろ」に入れるかどうかを返す。
function isSoon(item) {
  return item.days_until_recommended <= (item.interval_days <= SOON_DAYS ? 0 : SOON_DAYS);
}

function createListItem(item) {
  const days = item.days_until_recommended;
  const title = document.createElement('div');
  title.className = 'item-title';
  title.textContent = item.title;
  const schedule = document.createElement('div');
  schedule.className = 'item-schedule';
  schedule.append(createRemaining(item));
  if (days > 0 && isSoon(item)) {
    const date = document.createElement('div');
    date.className = 'item-date';
    date.textContent = formatDate(item.recommended_on);
    schedule.append(date);
  }

  const link = document.createElement('a');
  link.href = `/items/${item.id}`;
  link.classList.toggle('overdue', days < 0);
  link.classList.toggle('today', days === 0);
  link.append(createIcon(item), title, schedule);
  const li = document.createElement('li');
  li.append(link);
  return li;
}

// drawGroup は一覧の片方の組に項目を並べる。
function drawGroup(group, items) {
  group.hidden = items.length === 0;
  group.querySelector('ul').replaceChildren(...items.map(createListItem));
}

function findListLink(path) {
  return Array.from(listScreen.querySelectorAll('a')).find((link) => link.pathname === path);
}

function drawList() {
  const focused = list.contains(document.activeElement) ? document.activeElement.pathname : null;
  const items = Array.from(knownItems.values());
  drawGroup(soonGroup, items.filter(isSoon));
  drawGroup(laterGroup, items.filter((item) => !isSoon(item)));
  listEmpty.hidden = knownItems.size > 0;
  // 入れ替えで外れたフォーカスを、同じ項目へ戻す。
  if (focused !== null) findListLink(focused)?.focus({ preventScroll: true });
}

function drawDetail(item) {
  detailEdit.href = `/items/${item.id}/edit`;
  detailIcon.replaceChildren(createIcon(item));
  detailTitle.textContent = item.title;
  detailDescription.textContent = item.description || '説明はありません';
  detailDescription.classList.toggle('field-empty', item.description === '');
  detailInterval.textContent = `${item.interval_days}日毎`;
  const selected = [];
  detailWeekdays.querySelectorAll('span').forEach((day) => {
    const on = item.preferred_weekdays.includes(Number(day.dataset.weekday));
    day.classList.toggle('on', on);
    if (on) selected.push(day.textContent);
  });
  // 色だけでは読み上げに伝わらないので、選んでいる曜日を名前にする。
  detailWeekdays.setAttribute('aria-label', `希望の曜日:${selected.join('、') || '指定なし'}`);
  detailRecommended.textContent = formatDate(item.recommended_on, { year: 'numeric' });
  detailLastDone.textContent = item.last_done_on === null ? 'なし' : formatDate(item.last_done_on, { year: 'numeric' });
}

// setCompletionId は取り消せる記録を切り替え、「やった」ボタンの文言を合わせる。
function setCompletionId(id) {
  completionId = id;
  detailDone.textContent = id === null ? 'やった' : '記録しました(押すと取り消す)';
}

// drawFormIcon は、選んだ画像か、選んでいなければ今のアイコンを出す。
function drawFormIcon() {
  const hasIcon = editingItem !== null && editingItem.icon_url !== null;
  const base = hasIcon ? createIcon(editingItem) : addIcon.content.firstElementChild.cloneNode(true);
  const file = form.elements.icon.files[0];
  formIcon.setAttribute('aria-label', hasIcon || file ? 'アイコン画像を変更' : '画像を追加');
  if (!file) {
    formIcon.replaceChildren(base);
    return;
  }
  const url = URL.createObjectURL(file);
  const image = createImage(url);
  image.onload = () => URL.revokeObjectURL(url);
  image.onerror = () => {
    URL.revokeObjectURL(url);
    image.replaceWith(base);
  };
  formIcon.replaceChildren(image);
}

function setPressed(button, pressed) {
  button.setAttribute('aria-pressed', String(pressed));
}

// prepareForm は登録・編集の画面の入力を始めの状態にする。itemがnullなら登録にする。
function prepareForm(item) {
  editingItem = item;
  form.reset();
  if (item) {
    form.elements.title.value = item.title;
    form.elements.description.value = item.description;
    form.elements.interval_days.value = item.interval_days;
    form.elements.last_done_on.value = item.last_done_on ?? '';
  }
  formLastDone.hidden = item === null;
  // 隠すだけでは送られるので、登録では無効にする。
  form.elements.last_done_on.disabled = item === null;
  // ボタンの状態はform.reset()では戻らないので、登録でも入れ直す。
  form.elements.preferred_weekdays.forEach((button) => {
    setPressed(button, item !== null && item.preferred_weekdays.includes(Number(button.value)));
  });
  formHeading.textContent = item ? '項目を編集' : '項目を登録';
  formBack.href = item ? `/items/${item.id}` : '/';
  submitButton.textContent = item ? '保存' : '登録';
  deleteButton.hidden = item === null;
  drawFormIcon();
  showError(formError, '');
}

// setSending は送信中かどうかを切り替える。送っている間はボタンを押せなくして、二重に送るのを防ぐ。
function setSending(value) {
  sending = value;
  submitButton.disabled = value;
  deleteButton.disabled = value;
  detailDone.disabled = value;
  [formBack, detailBack, detailEdit].forEach((link) => link.classList.toggle('disabled', value));
}

// showScreen は画面を1つだけ出す。focusTargetを渡すと、フォーカスをそこへ移す。
function showScreen(screen, title, focusTarget) {
  screens.forEach((element) => { element.hidden = element !== screen; });
  document.title = title === '' ? APP_NAME : `${title} - ${APP_NAME}`;
  focusTarget?.focus({ preventScroll: true });
}

function showMessage(text, focusTarget) {
  message.textContent = text;
  showScreen(messageScreen, text, focusTarget);
}

async function openList(previousPath) {
  const thisVisit = visit;
  if (listLoaded) drawList();
  // 詳細から戻ったときは、その項目からキーボードの操作を続けられるようにする。
  const focusTarget = findListLink(previousPath) ?? listScreen.querySelector('h2');
  showScreen(listScreen, '', previousPath === null ? null : focusTarget);
  try {
    const items = await request('/api/items');
    if (thisVisit !== visit) return;
    knownItems.clear();
    items.forEach((item) => knownItems.set(item.id, item));
    listLoaded = true;
    drawList();
    showError(listError, '');
  } catch (error) {
    if (thisVisit !== visit) return;
    showError(listError, `一覧を読み込めませんでした: ${error.message}`);
  }
}

// openItem は詳細(editingがfalse)か編集の画面を出す。idはURLの文字列のまま受け取り、正しいかはサーバーに確かめる。
async function openItem(id, editing, moved) {
  const thisVisit = visit;
  const heading = (screen) => (moved ? screen.querySelector('h2') : null);
  const known = knownItems.get(Number(id));
  // 編集は、古い値を直して保存しないように、読み込みを待ってから出す。
  if (known && !editing) {
    drawDetail(known);
    showScreen(detailScreen, known.title, heading(detailScreen));
  } else {
    showMessage('読み込み中…', heading(messageScreen));
  }

  let item;
  try {
    item = await request(`/api/items/${id}`);
  } catch (error) {
    if (thisVisit !== visit) return;
    showMessage(error.status === 404 ? error.message : `項目を読み込めませんでした: ${error.message}`, heading(messageScreen));
    return;
  }
  if (thisVisit !== visit) return;
  knownItems.set(item.id, item);
  if (editing) {
    prepareForm(item);
    showScreen(formScreen, '項目を編集', heading(formScreen));
  } else {
    drawDetail(item);
    // すでに出しているときは、待つ間に動いたフォーカスを戻さない。
    showScreen(detailScreen, item.title, detailScreen.hidden ? heading(detailScreen) : null);
  }
}

// openCurrentPath は今のURLの画面を出す。
function openCurrentPath() {
  const previousPath = currentPath;
  const moved = previousPath !== null;
  currentPath = location.pathname;
  visit += 1;
  // 送信に成功して移ったときも、送信中に「戻る」で離れたときも、ここで送信中を解く。
  setSending(false);
  // 確認を出したままブラウザの「戻る」で移ることがある。開いたままだと移った先を操作できないので閉じる。
  deleteDialog.close();
  // 画面を移ったら、前に押した「やった」は取り消せなくする。
  setCompletionId(null);
  showError(detailError, '');

  if (currentPath === '/') {
    openList(previousPath);
    return;
  }
  if (currentPath === '/items/new') {
    prepareForm(null);
    showScreen(formScreen, '項目を登録', moved ? form.elements.title : null);
    return;
  }
  const match = currentPath.match(/^\/items\/([^/]+)(\/edit)?$/);
  if (match) {
    openItem(match[1], match[2] !== undefined, moved);
    return;
  }
  showMessage('ページが見つかりません', moved ? message : null);
}

// 履歴には、どの画面から移ってきたか(from)と、その前の画面(before)を残す。上の画面へ戻るときに、履歴を積まずに戻れるかを見分ける。
function pushPath(path) {
  history.pushState({ from: location.pathname, before: history.state?.from }, '', path);
  openCurrentPath();
  scrollTo(0, 0);
}

function replacePath(path) {
  history.replaceState(history.state, '', path);
  openCurrentPath();
  scrollTo(0, 0);
}

// cameFrom は、履歴の1つ前がpathの画面かどうかを返す。
function cameFrom(path) {
  return history.state?.from === path;
}

// アプリの中のリンクは、ページを読み直さずに移る。新しいタブで開く操作などは、ブラウザに任せる。
document.addEventListener('click', (event) => {
  const link = event.target.closest('a[href]');
  if (!link || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  // 送っている間は、結果を出す前に画面を離れないようにする。
  if (sending) return;
  if (link.hasAttribute('data-up') && cameFrom(link.pathname)) {
    history.back();
  } else {
    pushPath(link.pathname);
  }
});

window.addEventListener('popstate', openCurrentPath);

form.elements.icon.addEventListener('change', drawFormIcon);
formIcon.addEventListener('click', () => form.elements.icon.click());

form.elements.preferred_weekdays.forEach((button) => {
  button.addEventListener('click', () => setPressed(button, button.getAttribute('aria-pressed') !== 'true'));
});

// 登録・編集の画面では、どこに貼り付けても、クリップボードの画像をアイコンにする。
// 文字の貼り付けを邪魔しないように、既定の動きは止めない(画像は入力欄には入らない)。
document.addEventListener('paste', (event) => {
  if (formScreen.hidden || deleteDialog.open) return;
  const file = Array.from(event.clipboardData.files).find((f) => f.type.startsWith('image/'));
  if (!file) return;
  // ファイル選択の欄に入れて、選んだときと同じようにプレビューして送る。
  const transfer = new DataTransfer();
  transfer.items.add(file);
  form.elements.icon.files = transfer.files;
  drawFormIcon();
});

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (sending) return;
  const thisVisit = visit;
  const target = editingItem;
  showError(formError, '');
  setSending(true);
  let item;
  try {
    const data = new FormData(form);
    form.elements.preferred_weekdays.forEach((button) => {
      if (button.getAttribute('aria-pressed') === 'true') data.append(button.name, button.value);
    });
    const lastDone = form.elements.last_done_on;
    if (lastDone.validity.badInput) {
      // 打ちかけや存在しない日付は値が空になり、そのまま送ると「変えない」になる。サーバーに不正な値として返させる。
      data.set('last_done_on', 'invalid');
    } else if (target && lastDone.value === (target.last_done_on ?? '')) {
      // 変えていない日付は送らない。開いた後にほかの端末で記録した分を、古い日付で書き換えないようにする。
      data.delete('last_done_on');
    }
    const file = form.elements.icon.files[0];
    if (file && file.size > MAX_ICON_SIZE) {
      data.set('icon', await shrinkImage(file), 'icon');
    }
    item = target
      ? await request(`/api/items/${target.id}`, { method: 'PUT', body: data })
      : await request('/api/items', { method: 'POST', body: data });
  } catch (error) {
    // 送っている間にブラウザの「戻る」で離れていたら、今の画面には触らない。
    if (thisVisit !== visit) return;
    setSending(false);
    showError(formError, error.message);
    // 送信ボタンを無効にした間に外れたフォーカスを、入力欄へ戻す。
    form.elements.title.focus();
    formError.scrollIntoView({ block: 'nearest' });
    return;
  }

  knownItems.set(item.id, item);
  updatedAt.set(item.id, Date.now());
  if (thisVisit !== visit) {
    // 離れた先が一覧か詳細なら、結果が見えるように出し直す。
    if (!listScreen.hidden || !detailScreen.hidden) openCurrentPath();
    return;
  }
  // 戻る操作で入力の画面に戻らないように、履歴から外して詳細へ移る。
  const detailPath = `/items/${item.id}`;
  if (cameFrom(detailPath)) {
    history.back();
  } else {
    replacePath(detailPath);
  }
});

deleteButton.addEventListener('click', () => {
  if (sending) return;
  // 入力欄で書き換えた値ではなく、保存してあるタイトルを出す。
  deleteMessage.textContent = `「${editingItem.title}」を削除しますか?実施の記録も消え、元に戻せません。`;
  deleteDialog.showModal();
});

deleteCancel.addEventListener('click', () => deleteDialog.close());

deleteConfirm.addEventListener('click', async () => {
  // 閉じた後にもう一度届いた押下では、何もしない。
  if (sending || !deleteDialog.open) return;
  deleteDialog.close();
  const thisVisit = visit;
  const { id } = editingItem;
  showError(formError, '');
  setSending(true);
  try {
    await request(`/api/items/${id}`, { method: 'DELETE' });
  } catch (error) {
    if (thisVisit !== visit) return;
    setSending(false);
    showError(formError, error.message);
    deleteButton.focus({ preventScroll: true });
    formError.scrollIntoView({ block: 'nearest' });
    return;
  }

  knownItems.delete(id);
  updatedAt.delete(id);
  if (thisVisit !== visit) {
    // 離れた先が一覧か詳細なら、結果が見えるように出し直す。
    if (!listScreen.hidden || !detailScreen.hidden) openCurrentPath();
    return;
  }
  // 一覧→詳細→編集と移ってきたなら、一覧まで戻る。消した項目の画面を「戻る」の先に残さず、一覧のスクロール位置も保つ。
  if (cameFrom(`/items/${id}`) && history.state.before === '/') {
    history.go(-2);
  } else {
    replacePath('/');
  }
});

detailDone.addEventListener('click', async () => {
  if (sending) return;
  const thisVisit = visit;
  const path = currentPath;
  const url = `${path.replace(/^\/items\//, '/api/items/')}/completions`;
  const focused = document.activeElement === detailDone;
  const undoId = completionId;
  showError(detailError, '');
  setSending(true);
  let item;
  let newId = null;
  let failure = null;
  try {
    if (undoId === null) {
      ({ id: newId, item } = await request(url, { method: 'POST' }));
    } else {
      item = await request(`${url}/${undoId}`, { method: 'DELETE' });
    }
    knownItems.set(item.id, item);
  } catch (error) {
    failure = error;
  }
  if (thisVisit !== visit) {
    // 送っている間にブラウザの「戻る」で離れていた。離れた先が一覧か同じ項目の詳細なら、結果が見えるように出し直す。
    if (failure !== null) return;
    if (!listScreen.hidden) {
      openCurrentPath();
    } else if (!detailScreen.hidden && currentPath === path) {
      // 画面を開き直すと、戻った後に押した「やった」を取り消せなくなるので、内容だけを出し直す。
      drawDetail(item);
    }
    return;
  }
  setSending(false);
  if (failure === null) {
    setCompletionId(newId);
    drawDetail(item);
  } else {
    // 記録がもう無ければ、取り消せたのと同じなので、押す前の状態に戻す。
    if (undoId !== null && failure.status === 404) setCompletionId(null);
    showError(detailError, failure.message);
  }
  // ボタンを無効にした間に外れたフォーカスを戻す。
  if (focused) detailDone.focus({ preventScroll: true });
});

openCurrentPath();
