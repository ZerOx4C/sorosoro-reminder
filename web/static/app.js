'use strict';

// サーバーが受け付けるアイコン画像の上限(internal/handler の maxIconSize と同じ値)。
const MAX_ICON_SIZE = 2 * 1024 * 1024;
// 上限を超える画像を縮小するときの、長辺の長さ。PNGにしても上限を超えない大きさにする。
const SHRUNK_ICON_SIDE = 512;

const addButton = document.getElementById('add-item-button');
const dialog = document.getElementById('item-dialog');
const closeButton = document.getElementById('item-dialog-close');
const form = document.getElementById('item-form');
const submitButton = form.querySelector('button[type="submit"]');
const formError = document.getElementById('form-error');
const list = document.getElementById('item-list');
const listEmpty = document.getElementById('list-empty');
const listError = document.getElementById('list-error');

function showError(element, message) {
  element.textContent = message;
  element.hidden = message === '';
}

// request はAPIを呼び、応答のJSONを返す。失敗したら、画面に出すメッセージを持つ例外を投げる。
async function request(url, options) {
  let response;
  try {
    response = await fetch(url, options);
  } catch {
    throw new Error('サーバーに接続できませんでした');
  }
  const body = await response.json().catch(() => null);
  if (!response.ok || body === null) {
    throw new Error(body?.error ?? `サーバーでエラーが起きました(${response.status})`);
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

function createIcon(item) {
  if (item.icon_url !== null) {
    const image = document.createElement('img');
    image.className = 'icon';
    image.src = item.icon_url;
    image.alt = '';
    return image;
  }
  // アイコンが無い項目は、タイトルの最初の1文字を出す。
  const placeholder = document.createElement('span');
  placeholder.className = 'icon icon-default';
  placeholder.setAttribute('aria-hidden', 'true');
  placeholder.textContent = Array.from(item.title)[0];
  return placeholder;
}

function createListItem(item) {
  const title = document.createElement('div');
  title.textContent = item.title;
  const interval = document.createElement('div');
  interval.className = 'item-interval';
  interval.textContent = `${item.interval_days}日ごと`;
  const text = document.createElement('div');
  text.className = 'item-text';
  text.append(title, interval);

  const li = document.createElement('li');
  li.append(createIcon(item), text);
  return li;
}

async function loadItems() {
  try {
    const items = await request('/api/items');
    // 追加用のパネルは、フォーカスが外れないように取り外さず、項目だけを入れ替える。
    list.querySelectorAll('li:not(.add-panel)').forEach((li) => li.remove());
    list.append(...items.map(createListItem));
    listEmpty.hidden = items.length > 0;
    showError(listError, '');
  } catch (error) {
    showError(listError, `一覧を読み込めませんでした: ${error.message}`);
  }
}

// 送っている間はtrue。結果を出す前にダイアログを閉じないようにする。
let sending = false;

// setSending は送信中かどうかを切り替える。送っている間はボタンを押せなくして、二重の登録も防ぐ。
function setSending(value) {
  sending = value;
  submitButton.disabled = value;
  closeButton.disabled = value;
}

// openDialog は入力を空にしてから、登録のダイアログを開く。
function openDialog() {
  form.reset();
  showError(formError, '');
  dialog.showModal();
  form.elements.title.focus();
}

function closeDialog() {
  if (sending) return;
  dialog.close();
  addButton.focus();
}

// onOutsideTap は、ダイアログ自身(外側)で pointerdown と click の両方が起きたときだけ、外側のタップとみなす。
// 中で押し始めて外で離した操作(入力欄の文字の選択など)では閉じないようにする。
function onOutsideTap(target, handler) {
  let downOnTarget = false;
  target.addEventListener('pointerdown', (event) => {
    downOnTarget = event.target === target;
  });
  target.addEventListener('click', (event) => {
    if (event.target === target && downOnTarget) handler();
    downOnTarget = false;
  });
}

addButton.addEventListener('click', openDialog);
closeButton.addEventListener('click', closeDialog);
// Escでの閉じ方も、ボタンと同じにする。
dialog.addEventListener('cancel', (event) => {
  event.preventDefault();
  closeDialog();
});
onOutsideTap(dialog, closeDialog);

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  showError(formError, '');
  setSending(true);
  try {
    const data = new FormData(form);
    const file = form.elements.icon.files[0];
    if (file && file.size > MAX_ICON_SIZE) {
      data.set('icon', await shrinkImage(file), 'icon');
    }
    await request('/api/items', { method: 'POST', body: data });
  } catch (error) {
    showError(formError, error.message);
    // 送信ボタンを無効にした間に外れたフォーカスを、入力欄へ戻す。
    form.elements.title.focus();
    return;
  } finally {
    setSending(false);
  }
  closeDialog();
  await loadItems();
});

loadItems();
