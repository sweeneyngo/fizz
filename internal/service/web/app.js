"use strict";
const $ = (id) => document.getElementById(id);
let page = location.hash === "#usage" ? 3 : 0,
  source = "",
  state = "",
  selected,
  snap,
  ticket,
  busy = false;
const paths = {
  grid: "M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z",
  queue: "M3 5h18v14H3z M3 13h5l2 3h4l2-3h5",
  current: "M4 5h16v14H4z M8 2v6m8-6v6M4 10h16m-12 4h3",
  history: "M3 11a9 9 0 1 1 2 7M3 4v7h6m3-4v6l4 2",
  heart: "M12 21 3 12C-3 4 7 0 12 7c5-7 15-3 9 5Z",
  bookmark: "M6 3h12v18l-6-4-6 4Z",
  refresh:
    "M21 10a9 9 0 0 0-16-4L3 9m0-6v6h6M3 14a9 9 0 0 0 16 4l2-3m0 6v-6h-6",
  lock: "M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3",
  arrow: "M12 4v16m-7-7 7 7 7-7",
  back: "M20 12H4m7-7-7 7 7 7",
  check: "m4 13 5 5 11-12",
};
const icon = (k) =>
  '<svg class="i" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="' +
  paths[k] +
  '"/></svg>';
const seal =
  '<svg viewBox="0 0 112 112" class="seal" aria-hidden="true"><g stroke="currentColor" fill="none"><circle cx="56" cy="56" r="51" stroke-width="2.7"/><circle cx="56" cy="56" r="47.5"/><circle cx="56" cy="56" r="33" stroke-width="1.4"/><path id="circle" d="M56 16a40 40 0 1 1-.01 0" stroke="none"/><g stroke-width="3.4" stroke-linecap="round" stroke-linejoin="round"><path d="M29 56Q56 26 83 56Q56 86 29 56Z"/><circle cx="56" cy="56" r="11"/><path d="M56 30v6M43 33l3 6M69 33l-3 6M56 82v-6M43 79l3-6M69 79l-3-6"/></g></g><circle cx="56" cy="56" r="6" fill="currentColor"/><circle cx="59" cy="52" r="2.5" fill="#fffaed"/><text fill="currentColor" font-family="Arial" font-weight="900" font-size="10.5" letter-spacing="1.35"><textPath href="#circle" textLength="250">FIZZ • MEDIA ARCHIVE • FIZZ • MEDIA ARCHIVE • </textPath></text></svg>';
const palettes = [
  [
    "Matcha",
    "#085744",
    "#bd3815",
    "#f34a1e",
    "#152e28",
    "#455850",
    "#f6f3df",
    "#fffdf0",
    "#def376",
  ],
  [
    "Cherry",
    "#762247",
    "#ae3227",
    "#ff5445",
    "#38172b",
    "#654354",
    "#fff0ed",
    "#fff9f2",
    "#ffb6b2",
  ],
  [
    "Lagoon",
    "#005e81",
    "#aa361e",
    "#ff6b38",
    "#112e40",
    "#405969",
    "#e2f3f1",
    "#f5fffc",
    "#9ce6d8",
  ],
  [
    "Iris",
    "#4d27a1",
    "#b91e59",
    "#fa3585",
    "#211632",
    "#57466b",
    "#f1edff",
    "#fffbff",
    "#e1cef8",
  ],
  [
    "Cobalt",
    "#1739b4",
    "#b92535",
    "#dc2c3c",
    "#1b2339",
    "#525469",
    "#f8f3e6",
    "#fffcf4",
    "#ffe474",
  ],
];
function palette(i) {
  const [name, ...colors] = palettes[i];
  [
    "green",
    "red",
    "accent",
    "ink",
    "muted",
    "paper",
    "sheet",
    "highlight",
  ].forEach((k, j) => document.body.style.setProperty("--" + k, colors[j]));
  $("swatches").firstElementChild.textContent = name;
  $("swatches").querySelectorAll("button").forEach((button, j) => {
    button.setAttribute("aria-pressed", String(i === j));
  });
}
$("swatches").innerHTML = '<span aria-live="polite"></span>' + palettes
  .map(([name, ink, _, accent], i) =>
    `<button class="swatch" style="--tone:${ink};--pop:${accent}" aria-label="${name}" title="${name}" data-palette="${i}"></button>`)
  .join("");
palette(
  palettes[Number(localStorage.palette)] ? Number(localStorage.palette) : 0,
);

const sourceKeys = ["", "likes", "bookmarks"];
const reduce = matchMedia("(prefers-reduced-motion: reduce)");
const entrance = (element) => {
  if (!reduce.matches && element.animate)
    element.animate(
      [
        { opacity: 0.35, translate: "0 4px" },
        { opacity: 1, translate: "0 0" },
      ],
      { duration: 170, easing: "ease-out" },
    );
};
document.body.dataset.font = $("type").value =
  localStorage.type === "book" ? "book" : "modern";
$("nav").innerHTML = ["Queue", "Current", "History", "Usage"]
  .map(
    (name, i) =>
      '<button data-page="' +
      i +
      '">' +
      name +
      (i === 0
        ? ' <span class="num" aria-live="polite" id="total"></span>'
        : "") +
      "</button>",
  )
  .join("");
$("filters").innerHTML = ["All sources", "Likes", "Bookmarks"]
  .map(
    (name, i) =>
      '<button aria-label="' +
      name +
      '" data-source="' +
      i +
      '">' +
      icon(["grid", "heart", "bookmark"][i]) +
      "</button>",
  )
  .join("");
function updateTabs(count) {
  Array.from($("nav").children).forEach((b, i) => {
    b.classList.toggle("on", i === page);
    if (i === page) b.setAttribute("aria-current", "page");
    else b.removeAttribute("aria-current");
  });
  const n = $("total");
  if (n.textContent !== String(count)) {
    if (n.textContent && !reduce.matches) {
      n.classList.remove("changed");
      void n.offsetWidth;
      n.classList.add("changed");
    }
    n.textContent = count;
  }
}
function updateSource() {
  const index = sourceKeys.indexOf(source);
  $("filters").style.setProperty("--index", index);
  Array.from($("filters").children).forEach((b, i) => {
    b.classList.toggle("on", i === index);
    b.setAttribute("aria-pressed", String(i === index));
  });
}

const esc = (value) =>
  String(value ?? "").replace(/[&<>"']/g, (c) => "&#" + c.charCodeAt(0) + ";");
const date = (v) =>
  v && !v.startsWith("0001")
    ? new Date(v).toLocaleString(undefined, {
        dateStyle: "medium",
        timeStyle: "short",
      })
    : "No full refresh yet";
const title = (v) =>
  v === "indexed"
    ? "Link only"
    : v.charAt(0).toUpperCase() + v.slice(1).replaceAll("-", " ");
const nameOf = (r) =>
  (r.Kind === "animated_gif" ? "GIF" : title(r.Kind || "post")) +
  " · " +
  r.ID.slice(-6).toUpperCase();
const from = (s) =>
  [
    ["likes", "heart", "Like"],
    ["bookmarks", "bookmark", "Bookmark"],
  ]
    .map(([key, symbol, label]) =>
      s.includes(key)
        ? `<span class="source" role="img" title="${label}" aria-label="${label}">${icon(symbol)}</span>`
        : "",
    )
    .join("");
const badge = (r) =>
  `<span class="pill ${esc(r.State)}">${esc(title(r.State))}</span>`;
let notice;
function notify(msg) {
  clearTimeout(notice);
  $("toast").textContent = msg;
  notice = setTimeout(() => ($("toast").textContent = ""), 5500);
}

const access = document.documentElement.hasAttribute("data-access");
const tabKey = location.pathname === "/ui/" ? "tab" : "fizz.review.tab";
async function api(Op, params = {}, photo = null) {
  const res = await fetch("api", {
    redirect: "error",
    mode: "same-origin",
    cache: "no-store",
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Fizz-Tab": sessionStorage[tabKey] || "",
    },
    body: JSON.stringify({ Op, ...params }),
  });
  if (
    !/^(application\/json|image\/(jpeg|png|webp)|video\/mp4|text\/plain)(;|$)/i.test(
      res.headers.get("Content-Type") || "",
    ) ||
    res.status === 405 ||
    res.status >= 503
  ) {
    throw new Error("Fizz server unavailable. Reload to retry.");
  }
  if (Op === "thumbnail") {
    const field = key => new URLSearchParams("v=" + (res.headers.get("X-Fizz-" + key) || "")).get("v");
    if (photo && photos.get(params.ID) === photo && res.headers.has("X-Fizz-Text")) {
      Object.assign(photo, { text: field("Text"), name: field("Name"), handle: field("Handle"), author: field("Author") });
      paintCreator(params.ID, photo);
    }
  }
  if (!res.ok) {
    if (res.status === 401 && snap) {
      sessionStorage.removeItem(tabKey);
      location.reload();
    }
    throw new Error((await res.text()).trim());
  }
  if (/^(image\/(jpeg|png|webp)|video\/mp4)$/.test(res.headers.get("Content-Type")))
    return res.blob();
  return res.json();
}
async function run(fn) {
  if (busy) return;
  busy = true;
  const surface = $("dialog").open ? $("dialog") : document.body;
  const trigger = document.activeElement;
  surface.inert = true;
  try {
    await fn();
  } catch (e) {
    if (access && !snap) {
      $("status").textContent = "Couldn’t open Fizz. Reload to sign in again.";
    } else if (snap) notify(e instanceof TypeError || e instanceof SyntaxError
      ? "Lost contact with Fizz. Check History before trying again."
      : e.message);
    else if (
      e instanceof TypeError ||
      e instanceof SyntaxError ||
      e.message.startsWith("Fizz server unavailable")
    ) {
      $("pair").querySelector("h1").textContent = "Server offline";
      $("pair").querySelector("p").textContent =
        "The Fizz server isn’t connected. Reload to retry or sign in again.";
      for (const el of $("pair").querySelectorAll("label,code,.actions"))
        el.hidden = true;
      $("status").textContent = "";
    } else $("status").textContent = e.message;
  } finally {
    surface.inert = false;
    busy = false;
    if ($("dialog").open) {
      if (surface === document.body) dialogTrigger = trigger;
      $("cancel").focus();
    } else if (previewURL && trigger?.dataset?.action === "preview") {
      $("closePreview").focus({preventScroll:true});
    } else if (trigger?.id === "period") {
      $("period")?.focus({preventScroll:true});
    } else if (document.activeElement === document.body && trigger?.isConnected) {
      trigger.focus({preventScroll:true});
    }
  }
}
async function pair() {
  const result = await api("pair");
  sessionStorage[tabKey] = result.key;
  const command = () => {
    $("code").textContent =
      (result.hosted
        ? "docker compose exec fizz fizz-host pair "
        : "~/code/personal/fizz/local/fizz admin ui ") +
      result.code +
      ($("thumbs").checked ? " --thumbnails" : "");
  };
  $("thumbs").onchange = command;
  command();
  $("status").textContent = "";
}
let expiry;
async function load() {
  snap = await api("read");
  clearTimeout(expiry);
  expiry = setTimeout(
    () => {
      sessionStorage.removeItem(tabKey);
      location.reload();
    },
    Math.max(0, Date.parse(snap.Expires) - Date.now()),
  );
  $("pair").hidden = true;
  $("app").hidden = $("nav").hidden = false;
  clearPhotos();
  render();
  if (page === 3) await usage(usageMonth);
}
const print = `<svg class="print" aria-hidden="true" viewBox="0 0 440 240" preserveAspectRatio="xMidYMid slice">
<circle cx="113" cy="82" r="42" fill="var(--accent)"/>
<g fill="none" stroke="currentColor" stroke-width="1.6">
${Array.from({ length: 29 }, (_, i) => `<path transform="translate(0 ${i * 5})" d="M-6 114Q74 50 184 133T371 111Q411 75 449 83"/>`).join("")}
</g></svg>`;
const count = (rows) => new Set(rows.map((r) => r.Post)).size;
let limit = 50;
let position = 0;
let listView = false;
const pager = document.createElement("div");
pager.className = "pager";
$("board").prepend(pager);
function render() {
  const rows = snap.History.Rows || [],
    queue = rows.filter((r) => snap.Queued[r.ID]),
    current = rows.filter((r) => r.CurrentSources);
  const all = [queue, current, rows][page];
  updateTabs(queue.length);
  $("reviewTitle").hidden = $("board").hidden = page === 3;
  $("usage").hidden = page !== 3;
  if (page === 3) {
    visible.disconnect();
    endPreview();
    $("detail").replaceChildren();
    $("rows").replaceChildren();
    return;
  }
  updateSource();
  $("heading").textContent = [
    "Review queue",
    "Current posts",
    "Import history",
  ][page];
  const awaiting = queue.filter((r) => ["pending", "ready", "review"].includes(r.State)).length;
  const summary = queue.length === 1
    ? "One item left"
    : queue.length ? `${queue.length} items to check` : "No items to review";
  $("intro").textContent = [
    queue.length > 1 && awaiting && awaiting < queue.length ? `${summary} · ${awaiting} awaiting a label` : summary,
    `${count(current)} posts · ${count(current.filter((r) => r.CurrentSources.includes("likes")))} likes · ${count(current.filter((r) => r.CurrentSources.includes("bookmarks")))} bookmarks`,
    `${count(rows)} posts · ${rows.length} entries, including past likes and bookmarks`,
  ][page];
  $("refresh").innerHTML = icon("refresh") + "Refresh <span>links</span>";
  const statuses = ["", ...new Set(all.map((r) => r.State).sort())];
  if (page === 2) statuses.push("inactive");
  if (!statuses.includes(state)) state = "";
  $("filter").innerHTML = statuses
    .map(
      (v) =>
        `<option value="${esc(v)}" ${v === state ? "selected" : ""}>${esc(title(v) || "All statuses")}</option>`,
    )
    .join("");
  const sources = (r) => (page === 2 ? r.Sources : r.CurrentSources);
  const list = all.filter(
    (r) =>
      sources(r).includes(source) &&
      (!state ||
        (state === "inactive" ? !r.CurrentSources : r.State === state)),
  );
  const filtered = Boolean(source || state);
  const single = page === 0 && !listView && !filtered && list.length > 0;
  const found = list.findIndex((r) => r.ID === selected?.ID);
  // A saved or skipped item leaves the queue. Stay in place so the next tap
  // labels the item after it, not the first one.
  const index = found < 0 && selected
    ? Math.max(0, Math.min(position, list.length - 1))
    : Math.max(0, found);
  position = index;
  selected = list[index];
  if (!single) limit = Math.max(limit, index + 1);
  const shown = single ? [selected] : list.slice(0, limit);
  $("board").classList.toggle("filtered", filtered);
  $("board").classList.toggle("single", single);
  $("board").classList.toggle("empty-board", !list.length);
  pager.hidden = page !== 0 || !queue.length || (queue.length === 1 && single);
  pager.innerHTML = pager.hidden ? "" : `
    <button id="layout">${single ? icon("grid") + "List" : "Single view"}</button>
    ${single ? `<div>
      <button aria-label="Previous item" data-step="-1" ${index === 0 ? "disabled" : ""}>${icon("back")}</button>
      <span aria-live="polite">${index + 1} / ${queue.length}</span>
      <button aria-label="Next item" data-step="1" ${index === queue.length - 1 ? "disabled" : ""}>${icon("back")}</button>
    </div>` : ""}`;
  $("rows").innerHTML =
    shown
      .map(
        (r) =>
          `<button class="entry ${selected === r ? "selected" : ""}" aria-pressed="${selected === r}" data-id="${esc(r.ID)}"><span class="thumb">${print}${icon("lock")}</span><span><b>${esc(nameOf(r))}</b><span class="meta">${from(sources(r))} ${!r.CurrentSources ? " · Past" : ""}</span></span>${badge(r)}</button>`,
      )
      .join("") ||
    `<div class="empty">
       ${!filtered && page === 0 ? seal : ""}
       <h3>${filtered ? "No matching items" : page === 0 ? "All caught up" : "Nothing here yet"}</h3>
       ${filtered ? `<button class="text" data-page="${page}">Clear filters</button>` : page !== 2 ? '<button class="text" data-page="2">View history</button>' : ""}
     </div>`;
  if (!single && list.length > limit)
    $("rows").insertAdjacentHTML(
      "beforeend",
      `<button class="text" id="more">Show more · ${list.length - limit} left</button>`,
    );
  if (!selected) $("board").classList.remove("open");
  detail(selected);
  loadPhotos(shown);
  if (!page && snap.Thumbnails && selected?.State === "indexed") {
    const row = selected;
    setTimeout(() => {
      if (selected !== row || page || busy || $("dialog").open) return;
      run(async () => {
        const Nearby = list.filter(r => r !== row && r.State === "indexed").slice(0, 4).map(r => r.ID);
        await api("hydrate", { ID: row.ID, Nearby });
        snap = await api("read");
        const loaded = snap.History.Rows.find(r => r.Post === row.Post && snap.Queued[r.ID]);
        selected = loaded || row;
        if (loaded?.State === "indexed") throw new Error("Couldn’t load post details. Try again later.");
        render();
      });
    }, 0);
  }
}
const cardArt = {
  SFW: `<circle cx="64" cy="21" r="11" fill="currentColor"/>
    <path fill="currentColor" d="M5 53 32 19l19 22 12-9 22 21Z"/>
    <path stroke="var(--stock)" d="m24 31 8-9 10 12-9-4-4 4Z" fill="var(--stock)"/>
    <path d="M9 16h12M17 11h11M10 59h70M21 64h48"/>`,
  NSFW: `<path d="M48 9a24 24 0 1 0 21 36A26 26 0 0 1 48 9Z" fill="currentColor"/>
    <path d="M67 11v16m-8-8h16M14 26v10m-5-5h10m49 21v10m-5-5h10M29 8v7m-4-4h8"/>
    <circle cx="56" cy="30" r="2" fill="currentColor"/>`,
  Skip: `<path d="M16 28 82 7 62 56 44 40 33 49 34 35Z" fill="currentColor"/>
    <path stroke="var(--stock)" d="m34 36 43-26-34 30-9 9Z" fill="var(--stock)"/>
    <path stroke-dasharray="3 5" d="M5 56q21 16 20-1t-12-5q-4 20 26 5"/>`,
};
function decisionCard(label) {
  const skip = label === "Skip";
  return `<button class="decision-card" data-action="${skip ? "skip" : "resolve"}"
    ${skip ? "" : `data-label="${label}"`} aria-label="${skip ? "Skip item" : "Import as " + label}">
    <svg viewBox="0 0 90 72" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round">${cardArt[label]}</svg>
    <span>${label}</span>
  </button>`;
}
function operations(r) {
  if (!r.CurrentSources) return "";
  const action = (op, text, style = "primary") =>
    `<button class="${style}" data-action="${op}">${text}</button>`;
  if (r.State === "skipped") return action("reopen", "Reopen", "text");
  if (!snap.Queued[r.ID]) return "";
  const canSkip = !r.Destination && r.State !== "attention";
  if (snap.Missing?.[r.ID]) return canSkip ? action("skip", "Skip item", "text") : "";
  if (["pending", "ready", "review"].includes(r.State))
    return `<p class="hint">Preview keeps a copy on your Fizz server. Choose a label to save to Immich. Only keep media you have permission to copy.</p>
    <div class="decisions">
      ${decisionCard("SFW")}${decisionCard("NSFW")}${canSkip ? decisionCard("Skip") : ""}
    </div>`;
  let buttons = "";
  if (r.State === "indexed") buttons = action("inspect", "Load post details");
  if (
    r.State === "failed" ||
    (r.State === "attention" && r.Reason === "check-destination")
  )
    buttons = action("retry", "Try again");
  return `<div class="actions">${buttons}</div><div class="subactions">${canSkip ? action("skip", "Skip item", "text") : ""}</div>`;
}
const photos = new Map();
let previewURL;
function endPreview() {
  $("detail").querySelector("video")?.pause();
  if (previewURL) URL.revokeObjectURL(previewURL);
  previewURL = null;
}
function clearPhotos() {
  endPreview();
  for (const item of photos.values())
    if (item.url) URL.revokeObjectURL(item.url);
  photos.clear();
}
const eligible = (r) =>
  r.CurrentSources &&
  !snap.Missing?.[r.ID] &&
  r.Key &&
  [
    "pending",
    "review",
    "ready",
    "failed",
    "imported",
    "duplicate",
    "skipped",
    "attention",
  ].includes(r.State);
function paintCreator(id, item) {
  const handle = item.handle ? "@" + item.handle : "";
  const entry = document.querySelector(`.entry[data-id="${CSS.escape(id)}"] b`);
  if (entry && (handle || item.name)) entry.textContent = handle || item.name;
  if (selected?.ID !== id || !$("postTitle")) return;
  $("postTitle").textContent = item.name || handle || nameOf(selected);
  $("creatorHandle").textContent = item.name && handle ? handle : item.author ? "Creator ID " + item.author : "";
  $("postText").textContent = item.text || "";
}
function paintPhoto(id, url) {
  for (const el of document.querySelectorAll(".entry")) {
    if (el.dataset.id === id)
      el.querySelector(".thumb").innerHTML = `<img alt="" src="${url}">`;
  }
  if (selected?.ID === id && !previewURL) {
    const hero = $("detail").querySelector(".hero");
    if (hero && !hero.querySelector("img"))
      hero.insertAdjacentHTML(
        "afterbegin",
        `<img class="poster" alt="" src="${url}">`,
      );
  }
}
// Only load visible thumbnails. The server never buys details on this path.
const visible = new IntersectionObserver((entries) => {
  const ids = entries
    .filter((e) => e.isIntersecting && e.target.isConnected)
    .map((e) => e.target.dataset.id);
  for (let i = 0; i < ids.length; i += 20) requestPhotos(ids.slice(i, i + 20));
});
async function requestPhotos(ids) {
  for (const ID of ids) {
    if (photos.has(ID) || !snap?.Thumbnails) continue;
    if (!document.querySelector(`.entry[data-id="${CSS.escape(ID)}"]`))
      continue;
    const item = {};
    photos.set(ID, item);
    try {
      const data = await api("thumbnail", { ID }, item);
      if (photos.get(ID) !== item) return;
      item.url = URL.createObjectURL(data);
      paintPhoto(ID, item.url);
    } catch (error) {
      if (photos.get(ID) !== item) return;
      item.error = error.message;
      if (selected?.ID === ID && $("photoStatus"))
        $("photoStatus").textContent = "Thumbnail unavailable. Open the post on X before choosing a label.";

    }
  }
}
function loadPhotos(list) {
  visible.disconnect();
  if (!snap.Thumbnails) return;
  const ids = new Set(list.filter(r => eligible(r) || snap.Recovered?.[r.ID]).map((r) => r.ID));
  for (const el of $("rows").querySelectorAll(".entry")) {
    const id = el.dataset.id;
    if (!ids.has(id)) continue;
    const item = photos.get(id);
    if (item) paintCreator(id, item);
    if (item?.url) paintPhoto(id, item.url);
    else if (!item) {
      const target = $("board").classList.contains("single")
        ? $("detail").querySelector(".hero")
        : el;
      target.dataset.id = id;
      visible.observe(target);
    }
  }
}
function showPreview(blob) {
  endPreview();
  previewURL = URL.createObjectURL(blob);
  const hero = $("detail").querySelector(".hero");
  hero.classList.add("playing");
  const media = document.createElement(
    blob.type === "video/mp4" ? "video" : "img",
  );
  media.controls = true;
  media.playsInline = true;
  media.muted = true;
  media.alt = "Media preview";
  media.src = previewURL;
  media.onerror = () => {
    if (media.isConnected)
      notify("Preview unavailable in this browser. Open on X instead.");
  };
  hero.replaceChildren(media);
  $("closePreview").hidden = false;
}
function closePreview() {
  render();
  $("detail").querySelector(".reveal")?.focus({preventScroll:true});
}
function detail(r) {
  endPreview();
  if (!r) {
    $("detail").innerHTML =
      '<div class="empty">Select an entry to see its details.</div>';
    return;
  }
  const link = /^[0-9]+$/.test(r.Post)
    ? `<a class="source-link" href="https://x.com/i/status/${r.Post}" target="_blank" rel="noopener noreferrer">Open on X ↗</a>`
    : "";
  const score =
    r.Risk != null ? "NSFW score " + (100 * r.Risk).toFixed(1) + "%" : "";
  $("detail").innerHTML =
    seal +
    `<button class="text close" id="back">${icon("back")} Back to list</button>
 <div class="media-frame"><div class="hero">${print}${eligible(r) ? '<button class="reveal" data-action="preview" aria-label="Preview" title="Preview"><svg viewBox="0 0 32 32" aria-hidden="true"><path d="M10 6 26 16 10 26Z" fill="currentColor"/></svg></button>' : ""}</div>
 <button hidden id="closePreview" class="text">Close preview</button></div>
 <div class="decision">
 <div class="spread"><h2 id="postTitle" dir="auto">${esc(nameOf(r))}</h2><span class="meta">${from(r.CurrentSources || r.Sources)} ${badge(r)}</span></div>
 <div id="creatorHandle" class="hint"></div>
 <p dir="auto" id="postText" class="post-text"></p>
 ${link}
 <p id="photoStatus" class="hint">${snap.Recovered?.[r.ID] ? "Saved thumbnail from Immich. Post text wasn’t stored." : snap.Missing?.[r.ID] ? "No saved details for this item. Fizz won’t request them again." : photos.get(r.ID)?.error ? "Thumbnail unavailable. Open the post on X before choosing a label." : ""}</p>
 ${operations(r)}
 <details class="notes">
 <summary aria-label="Details and activity" title="Details and activity">•••</summary>
 <details><summary>Details</summary>
 <p class="hint">${[r.Label && r.Label !== "review" ? r.Label : "", score, r.Destination, r.CurrentSources ? "" : "Past source"].filter(Boolean).map(esc).join(" · ")}</p>
 <p class="hint">${esc(r.Reason)}</p>
 <p class="hint">Fizz ID ${esc(r.ID)} · Attempts ${r.Attempts}<br>Last full check · ${date(snap.Refreshed)}</p>

 </details>
 <details id="activity"><summary>Activity</summary><div id="events"></div></details></details></div>`;
  $("activity").ontoggle = async (e) => {
    if (!e.target.open) return;
    const el = $("events");
    el.textContent = "Loading…";
    try {
      const detail = await api("detail", { ID: r.ID });
      el.innerHTML = (detail.Events || [])
        .slice()
        .reverse()
        .map(
          (v) =>
            `<p class="hint"><b>${esc(title(v.State))}</b> · ${date(v.At)}<br>${esc(v.Reason)}</p>`,
        )
        .join("");
    } catch (error) {
      el.textContent = error.message;
    }
  };
}

async function prepare(Action, Label = "") {
  const r = selected;
  const result = await api("prepare", {
    Action,
    Label,
    ID: r?.ID || "",
    Revision: r ? snap.Revisions[r.ID] : "",
  });
  ticket = result.ticket;
  snap.Reserved = result.reserved;
  snap.Pages = result.pages;
  if (Action !== "retry") return confirmAction();
  $("refreshMode").hidden = true;
  $("prompt").textContent = "Try again?";
  $("explain").textContent = !r.Key ? "Check this post on X again."
    : r.Action === "assess" ? "Use the saved attachment for classification only."
    : "Check for an existing copy and finish saving to Immich" + (r.Override ? " as " + r.Override : "") + ".";
  $("yes").textContent = "Try again";
  $("dialog").showModal();
  $("cancel").focus();
}
const refreshIntent = Symbol("refresh");
function showRefresh() {
  dialogTrigger = $("refresh");
  ticket = refreshIntent;
  const first = !snap.Refreshed || snap.Refreshed.startsWith("0001");
  $("refreshMode").hidden = first;
  $("fullRefresh").checked = first;
  $("prompt").textContent = "Refresh links?";
  $("explain").textContent = first
    ? "Fizz will check all your likes and bookmarks to set up the queue. This uses X credits."
    : "Checking feeds and loading new post details uses X credits. Saved cards open locally. A full refresh also checks older posts.";
  $("yes").textContent = "Refresh links";
  $("dialog").showModal();
  $("cancel").focus();
}
async function confirmAction() {
  const Ticket = ticket;
  endPreview();
  $("dialog").close();
  document.body.inert = true;
  notify("Working…");
  try {
    const approval = Ticket === refreshIntent ? (await api("prepare", {
      Action: $("fullRefresh").checked ? "full" : "refresh",
    })).ticket : Ticket;
    const result = await api("confirm", { Ticket: approval });
    if (result instanceof Blob) {
      showPreview(result);
      notify("");
      return;
    }
    notify(result.message || "Check History for the result.");
  } finally {
    document.body.inert = false;
    if (!previewURL) {
      $("board").classList.remove("open");
      await load();
    }
  }
}
function reset() {
  selected = null;
  limit = 50;
  $("board").classList.remove("open");
  $("rows").scrollTop = 0;
  render();
  entrance($("board"));
}
$("type").onchange = (e) =>
  (document.body.dataset.font = localStorage.type = e.target.value);
$("filter").onchange = (e) => {
  state = e.target.value;
  reset();
};
let dialogTrigger;
$("dialog").onclose = () => {
  if ($("dialog").open) return;
  ticket = null;
  if (!busy && dialogTrigger?.isConnected) dialogTrigger.focus({preventScroll:true});
  dialogTrigger = null;
};
document.addEventListener("click", (e) => {
  const button = e.target.closest("button");
  if (!button || busy) return;
  const d = button.dataset;
  if (d.palette) {
    localStorage.palette = d.palette;
    palette(+d.palette);
    return;
  }
  if (d.page) {
    notify("");
    page = +d.page;
    if (button.closest("#nav")) listView = false;
    history.replaceState(null, "", page === 3 ? "#usage" : location.pathname);
    if (page === 3) run(() => usage(usageMonth));
    source = state = "";
    reset();
    return;
  }
  if (button.id === "layout" || d.step) {
    if (d.step) {
      const queue = snap.History.Rows.filter((r) => snap.Queued[r.ID]);
      selected = queue[queue.indexOf(selected) + Number(d.step)];
    } else {
      listView = !listView;
      source = state = "";
      $("board").classList.remove("open");
    }
    render();
    if (listView) $("rows").querySelector(".selected")?.scrollIntoView({block: "nearest"});
    const next = d.step ? pager.querySelector(`[data-step="${d.step}"]:enabled`) : $("layout");
    (next || pager.querySelector("[data-step]:enabled"))?.focus({preventScroll: true});
    entrance($("detail"));
    return;
  }
  if (d.source) {
    source = sourceKeys[+d.source];
    reset();
    return;
  }
  if (d.id) {
    selected = snap.History.Rows.find((r) => r.ID === d.id);
    $("board").classList.add("open");
    render();
    entrance($("detail"));
    if (innerWidth <= 760) {
      scrollTo(0, 0);
      $("back").focus({ preventScroll: true });
    } else $("rows").querySelector(".selected").focus({ preventScroll: true });
    return;
  }
  if (d.action) {
    $("detail").querySelector("video")?.pause();
    return run(() => prepare(d.action, d.label));
  }
  switch (button.id) {
    case "more": {
      const start = limit;
      limit += 50;
      render();
      $("rows").querySelectorAll(".entry")[start]?.focus();
      break;
    }
    case "back":
      if (previewURL) render();
      $("board").classList.remove("open");
      $("rows").querySelector(".selected")?.focus();
      break;
    case "refresh":
      showRefresh();
      break;
    case "closePreview":
      closePreview();
      break;
    case "connect":
      run(load);
      break;
    case "renew":
      run(pair);
      break;
    case "cancel":
      $("dialog").close();
      break;
    case "yes":
      run(confirmAction);
      break;
  }
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !e.shiftKey && !busy && !$("dialog").open && previewURL && !document.fullscreenElement) {
    closePreview();
    return;
  }
  if (e.key === "Escape" && e.shiftKey && snap && !busy) {
    clearPhotos();
    $("app").hidden = true;
    run(async () => {
      try {
        await api("lock");
      } finally {
        sessionStorage.removeItem(tabKey);
        if (access) location.replace("/cdn-cgi/access/logout");
        else location.reload();
      }
    });
  }
});
window.addEventListener("pagehide", clearPhotos);
window.addEventListener("pageshow", (e) => {
  if (e.persisted) location.reload();
});
run(async () => {
  if (access) {
    $("status").textContent = "Opening Fizz…";
    return load();
  }
  if (!sessionStorage[tabKey]) return pair();
  try {
    await load();
  } catch (e) {
    if (!snap) await pair();
    throw e;
  }
});

let usageMonth = "",
  usageRevision = "";
const money = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  maximumFractionDigits: 6,
});
const usageDate = new Intl.DateTimeFormat("en-US", {
  month: "short", day: "numeric", hour: "2-digit", minute: "2-digit",
  hourCycle: "h23", timeZone: "UTC",
});
function requestTable(lines, title) {
  if (!lines?.length) return "";
  return `<table><thead><tr><th>${title}</th><th>Requests</th></tr></thead>
    <tbody>${lines.map(l => `<tr><th scope="row">${esc(l.Feature)}</th><td>${l.Reservations}</td></tr>`).join("")}</tbody></table>`;
}
function readTable(resources) {
  if (!resources?.length) return "";
  return `<h3>Cost by resource</h3>
    <table><thead><tr><th>Resource</th><th>Reads</th><th>Estimate</th></tr></thead>
    <tbody>${resources.map(r => `<tr><th scope="row">${esc(r.Resource)}</th><td>${r.Count}</td><td>${money.format(r.Micros / 1e6)}</td></tr>`).join("")}</tbody></table>`;
}
async function usage(month) {
  const { report: u, revision } = await api("usage", { Month: month });
  usageMonth = u.Month;
  usageRevision = revision;
  const a = u.Charge;
  const activity = requestTable(u.Features, "Feature") + requestTable(u.Days, "Date · UTC");
  const reads = readTable(u.Resources);
  $("usage").innerHTML = `
    <div class="spread title"><h1>Usage</h1>
    <select id="period" aria-label="Usage month">${u.Months.map(m => `<option ${m === u.Month ? "selected" : ""} value="${m}">${m} UTC</option>`).join("")}</select></div>
    <div class="board">
      <section class="panel statement">
        <h3>Estimated X cost</h3>
        ${reads ? `<strong class="amount">${money.format(u.EstimatedMicros / 1e6)}</strong>
          <p class="hint">Tracked since ${usageDate.format(new Date(u.TrackedFrom))} UTC</p>`
          : '<p>No tracked reads</p>'}
        ${a ? `<div class="rule"></div><h3>X console total</h3>
          <strong class="amount">${money.format(a.Micros / 1e6)}</strong>
          <p class="hint">Entered ${usageDate.format(new Date(a.Recorded))} UTC</p>`
          : '<p class="hint">Check your <a href="https://console.x.com/" target="_blank" rel="noopener noreferrer">X console ↗</a> for actual spend.</p>'}
        <details>
          <summary>${a ? "Edit" : "Add"} console total</summary>
          <p class="hint">${a ? '<a href="https://console.x.com/" target="_blank" rel="noopener noreferrer">X console ↗</a> · ' : ""}Use Fizz’s monthly spend, excluding top-ups.</p>
          <label for="spend">Total in USD · ${u.Month}</label>
          <form id="chargeForm" class="actions"><input required id="spend" inputmode="decimal" autocomplete="off" placeholder="0.00" maxlength="14"><button type="submit" class="primary">Review total</button></form>
        </details>
      </section>
      ${reads || activity ? `<section class="ledger">
        ${reads}
        ${activity ? `<details><summary>Request activity</summary>${activity}</details>` : ""}
      </section>` : ""}
    </div>`;
  $("chargeForm").onsubmit = (e) => {
    e.preventDefault();
    run(prepareCharge);
  };
  $("period").onchange = (e) => run(() => usage(e.target.value));
  entrance($("usage"));
}
async function prepareCharge() {
  const ActualUSD = $("spend").value.trim();
  const { ticket: id } = await api("prepare", {
    Action: "usage",
    Month: usageMonth,
    ActualUSD,
    Revision: usageRevision,
  });
  ticket = id;
  $("refreshMode").hidden = true;
  $("prompt").textContent = "Save X spend?";
  $("explain").textContent =
    `Record ${money.format(Number(ActualUSD))} for ${usageMonth} UTC. This replaces any previous entry for that month. No X requests or payments.`;
  $("yes").textContent = "Save locally";
  $("dialog").showModal();
  $("cancel").focus();
}
