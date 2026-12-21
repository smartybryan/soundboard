"use strict";

const COLORS = [
  "#6d5bd0", "#2b6cb0", "#0f766e", "#2f855a", "#a16207",
  "#c05621", "#c53030", "#b83280", "#7b4b2a", "#4a5568",
];

const $ = (sel) => document.querySelector(sel);

const state = {
  buttons: [],
  arranging: false,
  filter: "",
  playingId: null,
  practiceId: null,
  take: null, // { blob, url } — your latest practice take, kept only in memory
};

// ---------- API ----------

async function api(method, path, body) {
  const opts = { method, headers: {} };
  if (body instanceof FormData) {
    opts.body = body;
  } else if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try { msg = (await res.json()).error || msg; } catch {}
    throw new Error(msg);
  }
  return res.status === 204 ? null : res.json();
}

async function load() {
  state.buttons = await api("GET", "/api/buttons");
  render();
}

function byId(id) {
  return state.buttons.find((b) => b.id === id);
}

// ---------- Playback ----------

const player = new Audio();
let queue = [];
let rafId = 0;

function playUrls(urls, ownerId = null) {
  stop();
  queue = urls.slice();
  state.playingId = ownerId;
  playNext();
  markPlaying();
}

function playNext() {
  const url = queue.shift();
  if (!url) { stop(); return; }
  player.src = url;
  player.currentTime = 0;
  player.play().catch((err) => {
    stop();
    if (err.name === "NotSupportedError") {
      alert("This browser can't play that sound's file format. MP3, M4A, WAV, or a recording made here will work.");
    } else if (err.name !== "AbortError") {
      console.error(err);
    }
  });
  tickProgress();
}

player.addEventListener("ended", () => (queue.length ? playNext() : stop()));

function stop() {
  queue = [];
  player.pause();
  cancelAnimationFrame(rafId);
  state.playingId = null;
  markPlaying();
}

function tickProgress() {
  cancelAnimationFrame(rafId);
  const step = () => {
    const bar = state.playingId && document.querySelector(`.tile[data-id="${state.playingId}"] .tile-progress`);
    if (bar && player.duration) {
      bar.style.width = `${(player.currentTime / player.duration) * 100}%`;
    }
    if (!player.paused) rafId = requestAnimationFrame(step);
  };
  rafId = requestAnimationFrame(step);
}

function markPlaying() {
  document.querySelectorAll(".tile").forEach((el) => {
    const on = el.dataset.id === state.playingId;
    el.classList.toggle("playing", on);
    if (!on) el.querySelector(".tile-progress").style.width = "0";
    el.querySelector(".tile-icon").textContent = state.arranging ? "" : on ? "■" : el.classList.contains("no-sound") ? "●" : "▶";
  });
}

function toggleButton(b) {
  if (!b.soundUrl) { openEditor(b, { record: true }); return; }
  if (state.playingId === b.id) { stop(); return; }
  setPractice(b.id);
  playUrls([b.soundUrl], b.id);
}

// ---------- Recording ----------

function pickMimeType() {
  const types = ["audio/webm;codecs=opus", "audio/webm", "audio/mp4", "audio/ogg;codecs=opus"];
  return types.find((t) => window.MediaRecorder && MediaRecorder.isTypeSupported(t)) || "";
}

class Recorder {
  async start(meterEl) {
    if (!navigator.mediaDevices?.getUserMedia) {
      throw new Error("This browser can't record here. Use http://localhost, not an IP address.");
    }
    // Turn off voice processing so the character voice is captured as you perform it.
    this.stream = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false },
    });
    const mimeType = pickMimeType();
    this.rec = new MediaRecorder(this.stream, mimeType ? { mimeType } : {});
    this.chunks = [];
    this.rec.ondataavailable = (e) => e.data.size && this.chunks.push(e.data);
    this.rec.start();
    this.startedAt = performance.now();
    this.watchLevel(meterEl);
  }

  watchLevel(meterEl) {
    if (!meterEl) return;
    this.ctx = new AudioContext();
    const analyser = this.ctx.createAnalyser();
    analyser.fftSize = 512;
    this.ctx.createMediaStreamSource(this.stream).connect(analyser);
    const data = new Uint8Array(analyser.fftSize);
    const bar = meterEl.firstElementChild;
    meterEl.hidden = false;
    const step = () => {
      analyser.getByteTimeDomainData(data);
      let peak = 0;
      for (const v of data) peak = Math.max(peak, Math.abs(v - 128));
      bar.style.width = `${Math.min(100, (peak / 128) * 140)}%`;
      this.raf = requestAnimationFrame(step);
    };
    step();
    this.meterEl = meterEl;
  }

  get seconds() {
    return Math.floor((performance.now() - this.startedAt) / 1000);
  }

  stop() {
    return new Promise((resolve) => {
      this.rec.onstop = () => {
        const blob = new Blob(this.chunks, { type: this.rec.mimeType || "audio/webm" });
        this.release();
        resolve(blob);
      };
      this.rec.stop();
    });
  }

  cancel() {
    if (this.rec && this.rec.state !== "inactive") {
      this.rec.onstop = null;
      this.rec.stop();
    }
    this.release();
  }

  release() {
    cancelAnimationFrame(this.raf);
    this.stream?.getTracks().forEach((t) => t.stop());
    this.ctx?.close();
    if (this.meterEl) this.meterEl.hidden = true;
  }
}

function extensionFor(type) {
  if (type.includes("mp4")) return ".m4a";
  if (type.includes("ogg")) return ".ogg";
  return ".webm";
}

const fmtTime = (s) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;

// Wires a record button: first click starts, second click stops and hands back the blob.
function recordButton(btn, meterEl, idleLabel, onDone, onError) {
  let recorder = null;
  let timer = 0;
  const reset = () => {
    clearInterval(timer);
    recorder = null;
    btn.classList.remove("recording");
    btn.textContent = idleLabel;
  };
  btn.addEventListener("click", async () => {
    if (recorder) {
      const r = recorder;
      reset();
      onDone(await r.stop());
      return;
    }
    stop();
    try {
      recorder = new Recorder();
      await recorder.start(meterEl);
    } catch (err) {
      recorder = null;
      onError(err.name === "NotAllowedError" ? new Error("Microphone access was blocked. Allow it in the browser's address bar.") : err);
      return;
    }
    btn.classList.add("recording");
    btn.textContent = "■ Stop 0:00";
    timer = setInterval(() => { if (recorder) btn.textContent = `■ Stop ${fmtTime(recorder.seconds)}`; }, 250);
  });
  return {
    get active() { return !!recorder; },
    cancel() { recorder?.cancel(); reset(); },
    async finish() { if (!recorder) return null; const r = recorder; reset(); return r.stop(); },
  };
}

// ---------- Board ----------

function visibleButtons() {
  const q = state.filter.trim().toLowerCase();
  if (!q) return state.buttons;
  return state.buttons.filter((b) => `${b.name} ${b.notes}`.toLowerCase().includes(q));
}

function render() {
  const grid = $("#grid");
  grid.classList.toggle("arranging", state.arranging);
  grid.replaceChildren();
  const list = visibleButtons();
  list.forEach((b, i) => grid.append(tileFor(b, i)));
  $("#empty").hidden = state.buttons.length > 0;
  $("#hint").hidden = state.buttons.length === 0;
  if (state.buttons.length > 0 && list.length === 0) {
    const p = document.createElement("p");
    p.className = "hint";
    p.textContent = "No voices match your search.";
    grid.append(p);
  }
  markPlaying();
  renderPractice();
}

function tileFor(b, i) {
  const el = document.createElement("button");
  el.type = "button";
  el.className = "tile" + (b.soundUrl ? "" : " no-sound");
  el.dataset.id = b.id;
  el.style.setProperty("--tile", b.color);
  el.setAttribute("aria-label", b.notes ? `${b.name}: ${b.notes}` : b.name);

  if (i < 10) {
    const key = document.createElement("span");
    key.className = "tile-key";
    key.textContent = String((i + 1) % 10);
    el.append(key);
  }
  const icon = document.createElement("span");
  icon.className = "tile-icon";
  icon.setAttribute("aria-hidden", "true");
  const name = document.createElement("span");
  name.className = "tile-name";
  name.textContent = b.name;
  const notes = document.createElement("span");
  notes.className = "tile-notes";
  notes.textContent = b.notes;
  const progress = document.createElement("span");
  progress.className = "tile-progress";
  el.append(icon, name, notes, progress);

  el.addEventListener("click", () => (state.arranging ? openEditor(b) : toggleButton(b)));

  if (state.arranging && !state.filter) {
    el.draggable = true;
    el.addEventListener("dragstart", (e) => {
      e.dataTransfer.setData("text/plain", b.id);
      e.dataTransfer.effectAllowed = "move";
      el.classList.add("dragging");
    });
    el.addEventListener("dragend", () => el.classList.remove("dragging"));
    el.addEventListener("dragover", (e) => { e.preventDefault(); el.classList.add("drop-target"); });
    el.addEventListener("dragleave", () => el.classList.remove("drop-target"));
    el.addEventListener("drop", (e) => {
      e.preventDefault();
      el.classList.remove("drop-target");
      moveButton(e.dataTransfer.getData("text/plain"), b.id);
    });
  }

  // The tile is itself a button, so the delete button sits beside it in a wrapper.
  const wrap = document.createElement("div");
  wrap.className = "tile-wrap";
  wrap.append(el);
  if (state.arranging) {
    const del = document.createElement("button");
    del.type = "button";
    del.className = "tile-delete";
    del.textContent = "✕";
    del.title = `Delete ${b.name}`;
    del.setAttribute("aria-label", `Delete ${b.name}`);
    del.addEventListener("click", async () => {
      try {
        await deleteVoice(b);
      } catch (err) {
        alert(`Couldn't delete "${b.name}": ${err.message}`);
      }
    });
    wrap.append(del);
  }
  return wrap;
}

// Asks first, then deletes the voice and its sound. Returns false if cancelled.
async function deleteVoice(b) {
  if (!confirm(`Delete "${b.name}" and its sound? This can't be undone.`)) return false;
  await api("DELETE", `/api/buttons/${b.id}`);
  if (state.playingId === b.id) stop();
  if (state.practiceId === b.id) { state.practiceId = null; clearTake(); }
  await load();
  return true;
}

async function moveButton(fromId, toId) {
  if (!fromId || fromId === toId) return;
  const before = state.buttons.slice();
  const from = state.buttons.findIndex((b) => b.id === fromId);
  const to = state.buttons.findIndex((b) => b.id === toId);
  if (from < 0 || to < 0) return;
  const [moved] = state.buttons.splice(from, 1);
  state.buttons.splice(to, 0, moved);
  render();
  try {
    await api("PUT", "/api/order", { ids: state.buttons.map((b) => b.id) });
  } catch (err) {
    state.buttons = before;
    render();
    alert(`Couldn't save the new order: ${err.message}`);
  }
}

// ---------- Practice bar ----------

function setPractice(id) {
  if (state.practiceId === id) return;
  state.practiceId = id;
  clearTake();
  renderPractice();
}

function clearTake() {
  if (state.take) URL.revokeObjectURL(state.take.url);
  state.take = null;
}

function renderPractice() {
  const b = byId(state.practiceId);
  const bar = $("#practice");
  if (!b) { bar.hidden = true; return; }
  bar.hidden = false;
  bar.style.setProperty("--practice-color", b.color);
  $("#practice-name").textContent = b.name;
  $("#practice-notes").textContent = b.notes;
  $("#p-ref").disabled = !b.soundUrl;
  $("#p-take").disabled = !state.take;
  $("#p-both").disabled = !state.take || !b.soundUrl;
}

const practiceRec = recordButton($("#p-rec"), $("#p-meter"), "● Record my take",
  (blob) => {
    clearTake();
    state.take = { blob, url: URL.createObjectURL(blob) };
    renderPractice();
  },
  (err) => alert(err.message));

$("#p-ref").addEventListener("click", () => {
  const b = byId(state.practiceId);
  if (b?.soundUrl) playUrls([b.soundUrl], b.id);
});
$("#p-take").addEventListener("click", () => state.take && playUrls([state.take.url]));
$("#p-both").addEventListener("click", () => {
  const b = byId(state.practiceId);
  if (b?.soundUrl && state.take) playUrls([b.soundUrl, state.take.url], b.id);
});
$("#p-edit").addEventListener("click", () => {
  const b = byId(state.practiceId);
  if (b) openEditor(b);
});
$("#p-close").addEventListener("click", () => {
  practiceRec.cancel();
  stop();
  state.practiceId = null;
  clearTake();
  renderPractice();
});

// ---------- Editor ----------

const editor = {
  dialog: $("#editor"),
  button: null,       // the button being edited, or null for a new one
  pending: null,      // { blob, filename } waiting to be uploaded on save
  previewUrl: null,
};

const swatches = $("#f-colors");
COLORS.forEach((c, i) => {
  const label = document.createElement("label");
  label.title = c;
  label.innerHTML = `<input type="radio" name="color" value="${c}"${i === 0 ? " checked" : ""}><span style="--c:${c}"></span>`;
  swatches.append(label);
});

function showError(msg) {
  const el = $("#f-error");
  el.textContent = msg || "";
  el.hidden = !msg;
}

function setPreview(url, status) {
  const audio = $("#f-audio");
  if (editor.previewUrl) URL.revokeObjectURL(editor.previewUrl);
  editor.previewUrl = url && url.startsWith("blob:") ? url : null;
  audio.hidden = !url;
  if (url) audio.src = url; else audio.removeAttribute("src");
  $("#f-sound-status").textContent = status;
}

function usePending(blob, filename, status) {
  editor.pending = { blob, filename };
  setPreview(URL.createObjectURL(blob), status);
}

const editorRec = recordButton($("#f-rec"), $("#f-meter"), "● Record",
  (blob) => usePending(blob, "recording" + extensionFor(blob.type), "New recording — Save to keep it, or record again."),
  (err) => showError(err.message));

$("#f-file").addEventListener("change", (e) => {
  const file = e.target.files[0];
  e.target.value = "";
  if (!file) return;
  if (file.size > 50 * 1024 * 1024) { showError("That file is larger than 50 MB."); return; }
  showError("");
  usePending(file, file.name, `${file.name} — Save to keep it.`);
});

function openEditor(b, { record = false } = {}) {
  stop();
  editor.button = b || null;
  editor.pending = null;
  showError("");
  $("#editor-title").textContent = b ? "Edit voice" : "New voice";
  $("#f-name").value = b?.name || "";
  $("#f-notes").value = b?.notes || "";
  const color = b?.color || COLORS[state.buttons.length % COLORS.length];
  const radio = swatches.querySelector(`input[value="${color}"]`) || swatches.querySelector("input");
  radio.checked = true;
  $("#f-delete").hidden = !b;
  if (b?.soundUrl) setPreview(b.soundUrl, "Current sound. Record or upload to replace it.");
  else setPreview(null, "No sound yet. Record one or upload a file.");
  editor.dialog.showModal();
  (record && b ? $("#f-rec") : $("#f-name")).focus();
}

editor.dialog.addEventListener("close", () => {
  editorRec.cancel();
  $("#f-audio").pause();
  setPreview(null, "");
  editor.pending = null;
});

$("#f-cancel").addEventListener("click", () => editor.dialog.close());

$("#editor-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  showError("");
  if (editorRec.active) {
    const blob = await editorRec.finish();
    if (blob) usePending(blob, "recording" + extensionFor(blob.type), "New recording.");
  }
  const input = {
    name: $("#f-name").value,
    notes: $("#f-notes").value,
    color: swatches.querySelector("input:checked").value,
  };
  const save = $("#f-save");
  save.disabled = true;
  try {
    let b = editor.button
      ? await api("PATCH", `/api/buttons/${editor.button.id}`, input)
      : await api("POST", "/api/buttons", input);
    // From here on, a retry should update rather than create a duplicate.
    editor.button = b;
    if (editor.pending) {
      save.textContent = "Uploading…";
      const form = new FormData();
      form.append("sound", editor.pending.blob, editor.pending.filename);
      b = await api("PUT", `/api/buttons/${b.id}/sound`, form);
    }
    editor.dialog.close();
    await load();
  } catch (err) {
    showError(err.message);
  } finally {
    save.disabled = false;
    save.textContent = "Save";
  }
});

$("#f-delete").addEventListener("click", async () => {
  const b = editor.button;
  if (!b) return;
  try {
    if (await deleteVoice(b)) editor.dialog.close();
  } catch (err) {
    showError(err.message);
  }
});

// ---------- Top bar & keyboard ----------

$("#add").addEventListener("click", () => openEditor(null));
document.querySelector('[data-action="add"]').addEventListener("click", () => openEditor(null));

$("#edit-toggle").addEventListener("click", (e) => {
  state.arranging = !state.arranging;
  e.currentTarget.setAttribute("aria-pressed", String(state.arranging));
  e.currentTarget.textContent = state.arranging ? "Done" : "Arrange";
  $("#hint").innerHTML = state.arranging
    ? "Drag voices to reorder them. Click one to edit it, or ✕ to delete it."
    : 'Click a voice to hear it. Keys <kbd>1</kbd>–<kbd>0</kbd> play the first ten, <kbd>Esc</kbd> stops.';
  stop();
  render();
});

$("#search").addEventListener("input", (e) => {
  state.filter = e.target.value;
  render();
});

document.addEventListener("keydown", (e) => {
  if (editor.dialog.open || e.metaKey || e.ctrlKey || e.altKey) return;
  const typing = e.target.closest("input, textarea");
  if (e.key === "Escape") {
    if (typing && e.target.value) return; // let Esc clear the search first
    stop();
    return;
  }
  if (typing || state.arranging) return;
  if (/^[0-9]$/.test(e.key)) {
    const index = e.key === "0" ? 9 : Number(e.key) - 1;
    const b = visibleButtons()[index];
    if (b) { e.preventDefault(); toggleButton(b); }
  }
});

load().catch((err) => {
  $("#grid").textContent = `Couldn't load the board: ${err.message}`;
});
