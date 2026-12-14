/* Browser prototype: credentials are not persisted; the screen-lock verifier is. */
"use strict";
const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const head = (title, actions = "", localize = true, meta = "") =>
  I18n.html`<div class="page-head"><div class="page-heading"><h1>${localize ? I18n.t(title) : title}</h1>${meta}</div>${actions ? `<div class="actions">${actions}</div>` : ""}</div>`;
const dataHead = (title, actions, meta) => head(title, actions, false, meta);
const editorSection = (title, description, content) =>
  I18n.html`<section class="editor-section"><div class="section-head"><h2>${I18n.t(title)}</h2>${description ? I18n.html`<p class="muted">${I18n.t(description)}</p>` : ""}</div><div class="editor-fields">${content}</div></section>`;
const resourceBar = (count, controls) =>
  `<div class="resource-bar">${controls}<small class="muted resource-count" role="status">${esc(I18n.t(count))}</small></div>`;
const resourceDetails = (label, facts, classes = "") =>
  I18n.html`<details class="resource-details ${classes}">
    <summary>${I18n.t(label)}</summary>
    <dl>${facts.map(([name, value]) => `<div><dt>${esc(I18n.t(name))}</dt><dd>${esc(value?.i18nParts ? I18n.t(value) : value)}</dd></div>`).join("")}</dl>
  </details>`;
const filterEmpty = (kind) =>
  I18n.html`<div class="filter-empty" hidden>${empty("没有匹配项", "清除筛选", `clear-filter:${kind}`)}</div>`;
function matchesHost(h, q) {
  return !q || [h.name, h.address, h.group].some((v) => String(v).toLowerCase().includes(q));
}
function matchesContainer(c, q) {
  return !q || [c.name, c.image, c.ports].some((v) => String(v).toLowerCase().includes(q));
}
function applyFilter(kind) {
  const isHost = kind === "host";
  const q = (isHost ? state.hostQuery : state.containerQuery).trim().toLowerCase();
  const rows = $$(`tbody tr[data-context^="${isHost ? "host" : "container"}:"]`);
  let visible = 0;
  rows.forEach((tr) => {
    const id = tr.dataset.context.split(":")[1];
    const item = (isHost ? hosts : containers).find((entry) => String(entry.id) === id);
    const show = !!item && (isHost ? matchesHost(item, q) : matchesContainer(item, q));
    tr.hidden = !show;
    if (show) visible++;
  });
  const count = $(".resource-count");
  if (count)
    count.textContent = I18n.t(isHost ? I18n.msg`共 ${visible} 台主机` : I18n.msg`容器 · ${visible} 项`);
  const wrap = rows[0]?.closest(".table-wrap");
  if (wrap) {
    wrap.hidden = visible === 0;
    const blank = $(".filter-empty", wrap.parentElement);
    if (blank) blank.hidden = visible !== 0;
  }
  refreshLayout();
}
const go = (label, path, style = "") =>
  I18n.html`<a class="btn ${style}" href="#/${path}">${I18n.t(label)}</a>`;
const empty = (text, label, action, symbol = "folder") =>
  I18n.html`<div class="empty">${icon(symbol)}<h2>${I18n.t(text)}</h2>${label ? button(label, action, "primary") : ""}</div>`;
const permissionDenied = () =>
  I18n.html`<section class="card">${empty("无权访问此页面", "返回总览", "nav:dashboard", "shield")}</section>`;
const demoBanner = () =>
  I18n.html`<p class="demo-note muted" role="note">当前为原型演示数据，不连接真实 VPS，也不会执行发布、SSH 或容器操作。</p>`;
const hosts = [
  {
    id: 1,
    name: "web-1",
    refreshedAt: "12-10 14:12",
    address: "203.0.113.10",
    user: "deploy",
    port: 22,
    group: "myapp-prod",
    online: true,
    cpu: 42,
    memory: 61,
    disk: 38,
    containers: 5,
    arch: "amd64",
  },
  {
    id: 2,
    name: "web-2",
    refreshedAt: "12-10 14:11",
    address: "203.0.113.11",
    user: "deploy",
    port: 22,
    group: "myapp-prod",
    online: true,
    cpu: 28,
    memory: 48,
    disk: 32,
    containers: 4,
    arch: "amd64",
  },
  {
    id: 3,
    name: "web-3",
    refreshedAt: "12-10 13:48",
    address: "203.0.113.12",
    user: "deploy",
    port: 22,
    group: "myapp-prod",
    online: false,
    cpu: 0,
    memory: 0,
    disk: 0,
    containers: 0,
    arch: "arm64",
  },
];
const hostGroups = [...new Set(hosts.map((host) => host.group).filter((group) => group && group !== "未分组"))];
function resetHostGroups() {
  hostGroups.splice(0, hostGroups.length, ...new Set(hosts.map((host) => host.group).filter((group) => group && group !== "未分组")));
}
const projects = [
  {
    id: 1,
    name: "myapp",
    path: "D:\\code\\myapp",
    dockerfile: "Dockerfile",
    image: "myapp",
    tag: "{git-sha}",
    platform: "auto",
    service: "web",
    hostIds: [1, 2, 3],
    files: ["docker-compose.yml", "docker-compose.prod.yml"],
    args: [["NODE_ENV", "production"]],
    env: [],
    ready: true,
    demo: true,
    demoName: "myapp",
  },
];
const history = [
  {
    id: 1,
    time: "2026-10-24 14:32:00",
    projectId: 1,
    project: "myapp",
    tag: "20261024-143200",
    result: "成功",
    tone: "success",
    duration: "1m 24s",
    targets: [1, 2],
    logs: ["[演示] 本地 Docker build 完成", "[演示] web-1 镜像传输完成", "[演示] web-1 Compose 启动成功", "[演示] web-1 HEALTHCHECK healthy", "[演示] web-2 镜像传输完成", "[演示] web-2 Compose 启动成功", "[演示] web-2 HEALTHCHECK healthy"],
  },
  {
    id: 2,
    time: "2026-10-24 11:08:00",
    projectId: 1,
    project: "myapp",
    tag: "20261024-110800",
    result: "失败",
    tone: "destructive",
    duration: "2m 12s",
    targets: [1, 2],
    logs: ["[演示] 本地 Docker build 完成", "[演示] web-1 镜像传输完成", "[演示] web-1 Compose 启动成功", "[演示] web-1 健康检查超过 120s 仍未就绪", "[演示] web-2 镜像传输完成", "[演示] web-2 Compose 启动成功", "[演示] web-2 健康检查超过 120s 仍未就绪", "[演示] 具体根因未记录，需查看远端容器日志"],
  },
  {
    id: 3,
    time: "2026-10-23 18:40:00",
    projectId: 1,
    project: "myapp",
    tag: "20261023-184000",
    result: "已启动，未验证就绪",
    tone: "warning",
    duration: "48s",
    targets: [1],
    logs: ["[演示] 本地 Docker build 完成", "[演示] web-1 镜像传输完成", "[演示] web-1 Compose 启动成功", "[演示] web-1 容器运行中，但没有有效的 HEALTHCHECK，无法确认服务就绪"],
  },
];
const demoReleaseImages = new Set();
const containers = hosts.flatMap((h) => [
  {
    id: `${h.id}-1`,
    host: h.id,
    name: "myapp-web-1",
    image: "myapp:20261024-143200-" + h.arch,
    state: "running",
    ports: "0.0.0.0:8080 → 3000",
    cpu: "2%",
    memory: "120 MB",
  },
  {
    id: `${h.id}-2`,
    host: h.id,
    name: "myapp-redis-1",
    image: "redis:7-alpine",
    state: "running",
    ports: "127.0.0.1:6379 → 6379",
    cpu: "0.2%",
    memory: "18 MB",
  },
  {
    id: `${h.id}-3`,
    host: h.id,
    name: "old-worker",
    image: "worker:old",
    state: "exited",
    ports: "—",
    cpu: "—",
    memory: "—",
  },
]);
function containerActions(c) {
  return I18n.html`<div class="actions">${button("日志", `logs:${c.id}`, "ghost")}${menu([button("启动", `container-start:${c.id}`, "ghost", c.state === "running" ? "disabled" : ""), button("停止", `container-stop:${c.id}`, "ghost", c.state !== "running" ? "disabled" : ""), button("重启", `container-restart:${c.id}`, "ghost"), button("删除", `container-delete:${c.id}`, "ghost destructive", c.state === "running" ? "disabled" : "")])}</div>`;
}
// History snapshots deliberately do not depend on later edits to host/project settings.
history.forEach((record) => {
  record.rows = record.targets.map((id) => {
    const h = hosts.find((h) => h.id === id);
    return {
      id,
      name: h.name,
      arch: h.arch,
      image: `myapp:${record.tag}-${h.arch}`,
      status: record.result,
      tone: record.tone,
      phase: record.tone === "destructive" ? "健康检查超时" : "完成",
      elapsed: "—",
      reason: record.tone === "destructive" ? "健康检查超过 120s 仍未就绪；具体根因未记录，需查看远端容器日志。" : "",
      materials: record.tone !== "destructive",
    };
  });
});
hosts.forEach((h) => {
  h.trustedAddress = h.address;
  h.trustedPort = h.port;
});
const state = {
  route: "dashboard",
  id: 0,
  tab: "",
  view: "normal",
  stage: "p1",
  group: "all",
  containerHost: 1,
  theme: "system",
  sidebarCollapsed: false,
  hostQuery: "",
  containerQuery: "",
  dock: { open: false, expanded: false, activeKey: "", tabs: [] },
  keep: 3,
  autoCleanup: false,
  hostCollectionIntervalSeconds: 60,
  hostCollectionCustom: false,
  alerts: { cpu: 90, memory: 90, disk: 90, duration: "5 分钟" },
  historyPage: 0,
  undoSkip: null,
  backupTab: "local",
  settingsSection: "retention",
  s3: {
    endpoint: "",
    region: "us-east-1",
    bucket: "",
    prefix: "devingpanel/",
    pathStyle: false,
  },
  docker: true,
  previewDockerMissing: false,
  previewMirrors: false,
  previewYamlProject: false,
  previewYamlError: false,
  deploy: null,
  selectedProject: 1,
  selectedHosts: [],
  adjustingTargets: false,
  releaseStep: 1,
  releaseReview: null,
  parallel: 1,
  scenario: "success",
  registry: false,
  registryAddress: "",
  registryUser: "",
  registryDraftAddress: "",
  registryDraftUser: "",
  registryConfigured: false,
  imagesRemoved: [],
  follow: true,
};
let logTimer;
let pendingTabFocus = "";
let firstRender = true, lastInputWasKeyboard = false;
let pendingManifestFocus = "";
let renderedHash = "";
try {
  state.theme = localStorage.getItem("devingpanel-theme") || "system";
} catch {}
const navItems = [
  ["dashboard", "总览", "grid"],
  ["hosts", "主机", "server"],
  ["projects", "项目", "folder"],
  ["deploy", "发布", "rocket"],
  ["containers", "容器", "box"],
  ["settings", "设置", "settings"],
];
function settingsSections() {
  return [
    ["retention", "发布保留策略", "box"],
    ["appearance", "外观", "sun"],
    ...(state.stage === "p0" ? [] : [["registry", "镜像仓库", "server"], ["backup", "备份与恢复", "cloud"]]),
    ...(state.stage === "p2" ? [["alerts", "告警", "alert"]] : []),
    ["environment", "本地环境", "terminal"],
    ...(state.stage === "p0" ? [] : [["security", "安全", "shield"]]),
  ];
}
function theme(value) {
  state.theme = value;
  const root = document.documentElement;
  const dark = value === "dark" || (value === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  const changed = root.classList.contains("dark") !== dark;
  if (changed) {
    root.classList.add("switching-theme");
    root.classList.toggle("dark", dark);
    getComputedStyle(document.body).backgroundColor;
    root.classList.remove("switching-theme");
  }
  const toggle = $('#topbar [data-action="theme"]');
  if (toggle && changed) {
    toggle.innerHTML = icon(dark ? "sun" : "moon");
    toggle.setAttribute("aria-label", I18n.t(dark ? "切换至浅色" : "切换至深色"));
    toggle.title = toggle.getAttribute("aria-label");
  }
  $$('[name="theme"]').forEach((radio) => { radio.checked = radio.value === value; });
  try {
    localStorage.setItem("devingpanel-theme", value);
  } catch {}
}
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () =>
  theme(state.theme),
);
const TOAST_TONES = ["success", "info", "warning", "error"];
// Enough time to read on touch screens, where there is no hover.
const TOAST_DURATION = { success: 5000, info: 8000, warning: 10000, error: 12000 };
const toastEntries = new Map();
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
function transitionFrom(element, from, duration = 150) {
  if (!element || reducedMotion.matches || ScreenLock.isLocked || !element.animate) return;
  element.getAnimations().filter((item) => item.id === "panel-feedback").forEach((item) => item.cancel());
  element.animate([from, {}], { duration, easing: "cubic-bezier(.16,1,.3,1)", id: "panel-feedback" });
}
reducedMotion.addEventListener("change", () => {
  if (reducedMotion.matches) document.getAnimations().filter((item) => item.id === "panel-feedback").forEach((item) => item.finish());
});
function removeToast(el, expired = false) {
  for (const [key, entry] of toastEntries)
    if (entry.el === el) {
      clearTimeout(entry.timer);
      toastEntries.delete(key);
    }
  const remove = () => {
    const others = $$(".toast").filter((notice) => notice !== el);
    const tops = others.map((notice) => notice.getBoundingClientRect().top);
    el.remove();
    others.forEach((notice, index) => {
      const offset = tops[index] - notice.getBoundingClientRect().top;
      if (offset) transitionFrom(notice, { translate: `0 ${offset}px` });
    });
  };
  if (expired && !reducedMotion.matches && el.isConnected && el.animate) {
    el.inert = true;
    el.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 120, id: "panel-feedback" }).finished.then(remove, remove);
  } else remove();
}
function toast(text, errorOrOptions = false) {
  // Keep the boolean signature: true was and remains an error toast.
  const options = errorOrOptions === true ? { tone: "error" }
    : errorOrOptions && typeof errorOrOptions === "object" ? errorOrOptions
    : { tone: "info" };
  const tone = TOAST_TONES.includes(options.tone) ? options.tone : "info";
  const message = I18n.t(text);
  const key = tone + "\u0000" + message;
  const now = Date.now();
  const recent = toastEntries.get(key);
  if (recent?.el.isConnected && now - recent.at < 3000) {
    clearTimeout(recent.timer);
    recent.at = now;
    recent.timer = setTimeout(() => removeToast(recent.el, true), TOAST_DURATION[tone]);
    return recent.el;
  }
  for (const [k, entry] of toastEntries)
    if (!entry.el.isConnected) toastEntries.delete(k);
  const el = document.createElement("div");
  el.className = "toast" + (tone === "error" ? " error" : "") + " toast--" + tone;
  el.innerHTML = I18n.html`${icon(tone === "success" ? "check" : tone === "info" ? "info" : "alert")}<span>${esc(message)}</span>`;
  if (options.action?.action && options.action?.label) {
    el.insertAdjacentHTML("beforeend", I18n.html`<button type="button" class="toast-action" data-action="${esc(options.action.action)}">${esc(I18n.t(options.action.label))}</button>`);
    el.classList.add("toast--action");
  }
  const regions = $$(".toast-region", $("#toasts"));
  (regions[tone === "error" ? 1 : 0] || $("#toasts")).append(el);
  const entry = { el, at: now, timer: 0 };
  entry.timer = setTimeout(() => removeToast(el, true), TOAST_DURATION[tone]);
  toastEntries.set(key, entry);
  const live = [...toastEntries.values()];
  while (live.length > 3) removeToast(live.shift().el);
  return el;
}
function modal(
  title,
  content,
  footer = "",
  wide = false,
  sheet = false,
  localizeTitle = true,
) {
  BackupUI.cancelRead();
  const el = $(sheet ? "#sheet" : "#dialog");
  el.inert = false;
  el.classList.toggle("wide", wide);
  el.classList.remove("host-dialog", "terminal-dialog");
  el.setAttribute("aria-labelledby", el.id + "-title");
  el.innerHTML = I18n.html`<div class="dialog-head"><h2 id="${el.id}-title">${localizeTitle ? I18n.t(title) : title}</h2>${ib("close", "关闭", "close")}</div>${content}${footer ? I18n.html`<div class="dialog-foot">${footer}</div>` : ""}`;
  if (!el.open) el.showModal();
  refreshLayout();
}
function close() {
  // Invalidate the current operation synchronously; a delayed close event must
  // not cancel a newer file read started immediately after dismissal.
  if ($("#dialog").open) {
    BackupUI.onClose();
    ScreenLock.onDialogDismiss();
  }
  $$("#dialog[open],#sheet[open]").forEach((dialog) => {
    dialog.close();
    dialog.inert = true;
    if (dialog.querySelector("input, textarea")) dialog.replaceChildren();
  });
}
function confirmAction(title, message, action, label = "确认", demo = false) {
  modal(
    title,
    (demo ? demoNote() : "") + I18n.html`<p>${I18n.t(message)}</p>`,
    button("取消", "close") + button(label, action, "danger"),
  );
}
function setNavDrawer(open, restoreFocus = true) {
  const sidebar = $("#sidebar"), scrim = $("#nav-scrim");
  if (!sidebar) return;
  const wasOpen = sidebar.classList.contains("open");
  sidebar.classList.toggle("open", open);
  const menuButton = $('#topbar [data-action="menu"]');
  menuButton?.setAttribute("aria-expanded", String(open));
  if (scrim) scrim.hidden = !open;
  // The topbar stays reachable; only the page behind the drawer is inert.
  $$(".workspace, #statusbar").forEach((el) => {
    if (open) el.setAttribute("inert", "");
    else el.removeAttribute("inert");
  });
  if (open && !wasOpen) $("#sidebar nav a")?.focus({ preventScroll: true });
  else if (!open && wasOpen && restoreFocus && (sidebar.contains(document.activeElement) || document.activeElement === scrim))
    menuButton?.focus({ preventScroll: true });
}
$("#nav-scrim")?.addEventListener("click", () => setNavDrawer(false));
function parseRoute() {
  const restoreSettingsSelect = document.activeElement?.matches('select[name="settings-section"]');
  close();
  BackupUI.cancelRead();
  const [route = "dashboard", id, tab] = location.hash
    .replace(/^#\/?/, "")
    .split("/");
  state.route = navItems.some((n) => n[0] === route) ? route : "dashboard";
  state.id = Number(id) || 0;
  if (state.route === "settings") state.settingsSection = id || "retention";
  state.tab = tab || "";
  state.view = "normal";
  state.historyPage = 0;
  // Drop inert before render so route focus can move into the page.
  setNavDrawer(false, false);
  render();
  if (restoreSettingsSelect && state.route === "settings")
    $('select[name="settings-section"]')?.focus({ preventScroll: true });
  // Initial load has no focus intent: leave focus on body so Tab enters the
  // topbar. Later keyboard-driven route changes still focus the content.
  if (!firstRender && lastInputWasKeyboard && !document.activeElement?.closest?.("#content")) {
    const content = $("#content");
    content.classList.add("programmatic-focus");
    content.focus({ preventScroll: true });
  }
  firstRender = false;
  renderedHash = location.hash;
}
function dockerSetup() {
  return I18n.html`<section class="docker-setup"><div class="docker-setup-icon">${icon("box")}</div><h1>请先安装本机 Docker</h1><p>已安装 Docker 时，请启动引擎并重新检测。首次安装可查看下方指引。</p><div class="row wrap">${button("查看安装指引", "docker-setup", "primary")}${button("重新检测", "docker-detect")}${button("原型预览选项", "preview", "ghost")}</div><small>此网页原型不检测本机软件；可在“原型预览选项”中模拟 Docker 可用状态。</small></section>`;
}
function refreshLayout() {
  const trend = $(".monitor-trend");
  if (trend) {
    const wide = matchMedia("(min-width: 1600px)").matches;
    if (wide && !trend.parentElement.classList.contains("with-trend")) {
      trend.dataset.compactOpen = String(trend.open);
      trend.open = true;
    } else if (!wide && trend.parentElement.classList.contains("with-trend")) {
      trend.open = trend.dataset.compactOpen === "true";
    }
    trend.parentElement.classList.toggle("with-trend", wide);
  }
  const focusedDisclosure = document.activeElement?.closest(".resource-details");
  $$(".table-wrap table").forEach((table) => {
    const wrap = table.closest(".table-wrap");
    const resource = !!table.closest(".resource-table, .resource-section");
    const compact = !!wrap.closest(".host-list, .project-list, .container-list, .history-list");
    const narrow = wrap.clientWidth < 1080;
    const records = innerWidth <= 1023 || (resource && !compact && narrow);
    wrap.classList.toggle("compact-table", compact && innerWidth >= 1024 && narrow);
    if (wrap.classList.contains("records") === records && table.tBodies[0].rows[0]?.cells[0]?.hasAttribute("data-label")) return;
    wrap.classList.toggle("records", records);
    const headers = [...table.tHead.rows[0].cells].map((cell) => cell.textContent);
    [...table.tBodies[0].rows].forEach((row) => [...row.cells].forEach((cell, index) => {
      cell.dataset.label = headers[index] || "";
      // The thead stays in the accessibility tree as the only column-name
      // source; the visual field label is aria-hidden and never duplicated.
      $$(".cell-label", cell).forEach((label) => label.remove());
      if (records && cell.dataset.label)
        cell.insertAdjacentHTML("afterbegin", I18n.html`<span class="cell-label" aria-hidden="true">${esc(cell.dataset.label)}</span>`);
    }));
  });
  if (focusedDisclosure && !focusedDisclosure.getClientRects().length)
    $(".resource-name", focusedDisclosure.closest("tr"))?.focus({ preventScroll: true });
  $$('.tabs').forEach((strip) => {
    const active = $('[aria-selected="true"]', strip);
    if (!active) return;
    const bounds = strip.getBoundingClientRect(), item = active.getBoundingClientRect();
    if (item.left < bounds.left) strip.scrollLeft -= bounds.left - item.left + 4;
    else if (item.right > bounds.right) strip.scrollLeft += item.right - bounds.right + 4;
    strip.nextElementSibling.hidden = strip.scrollWidth <= strip.clientWidth + 1;
  });
}
window.addEventListener("resize", refreshLayout);
let contentWidth = 0;
new ResizeObserver(([entry]) => {
  if (contentWidth === entry.contentRect.width) return;
  contentWidth = entry.contentRect.width;
  refreshLayout();
}).observe($("#content"));
function captureMotion() {
  if (firstRender || reducedMotion.matches || ScreenLock.isLocked) return;
  const previousTab = $('.tabs [aria-selected="true"]');
  const previousRect = previousTab?.getBoundingClientRect();
  const rows = new Map($$(".host-list tr[data-context], .project-list tr[data-context]")
    .map((row) => [row.dataset.context, row.getBoundingClientRect().top]));
  return () => {
    const selected = $('.tabs [aria-selected="true"]');
    if (selected && previousTab && previousTab.id !== selected.id && document.getElementById(previousTab.id)) {
      const rect = selected.getBoundingClientRect();
      if (rect.width && previousRect.width && Math.abs(rect.top - previousRect.top) < 2) {
        selected.style.setProperty("--tab-from", `${previousRect.left - rect.left}px`);
        selected.style.setProperty("--tab-scale", previousRect.width / rect.width);
        selected.classList.add("moving-tab");
        const restoreTab = () => selected.classList.remove("moving-tab");
        selected.addEventListener("animationend", restoreTab, { once: true });
        selected.addEventListener("animationcancel", restoreTab, { once: true });
      }
      transitionFrom(document.getElementById(selected.getAttribute("aria-controls")), { opacity: .4 });
    } else if (location.hash !== renderedHash) {
      transitionFrom($("#content"), { opacity: .3, translate: "0 6px" }, 180);
    } else if (rows.size) {
      const current = $$(".host-list tr[data-context], .project-list tr[data-context]");
      if (current.length === rows.size) return;
      for (const row of current) {
        const top = rows.get(row.dataset.context);
        if (top === undefined) transitionFrom(row, { opacity: 0 });
        else {
          const offset = top - row.getBoundingClientRect().top;
          if (offset) transitionFrom(row, { translate: `0 ${offset}px` }, 180);
        }
      }
    }
  };
}
function renderNavigation() {
  const sidebar = $("#sidebar");
  const structure = `${I18n.locale}:${state.docker}:${state.stage}`;
  if (sidebar.dataset.structure !== structure) {
    sidebar.dataset.structure = structure;
    const sidebarLink = ([id, label, symbol]) => state.docker
      ? I18n.html`<a href="#/${id}" title="${esc(I18n.t(label))}">${icon(symbol)}<span class="nav-label">${I18n.t(label)}</span></a>`
      : I18n.html`<span class="nav-disabled" title="${esc(I18n.t(label))}" aria-disabled="true">${icon(symbol)}<span class="nav-label">${I18n.t(label)}</span></span>`;
    sidebar.innerHTML = I18n.html`<nav>${navItems
      .filter(([id]) => id !== "settings" && (state.stage !== "p0" || id !== "containers"))
      .map(sidebarLink).join("")}
      ${state.docker ? button(icon("search") + I18n.t("快速跳转"), "command-palette", "drawer-command ghost", "", false) : ""}
      <div class="sidebar-bottom">${sidebarLink(navItems.find(([id]) => id === "settings"))}</div>
    </nav>`;
  }
  for (const link of $$("nav a", sidebar)) {
    const current = link.hash === `#/${state.route}`;
    link.classList.toggle("active", current);
    if (current) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
}
function render() {
  const animateChanges = captureMotion();
  const focused = document.activeElement;
  const focusKey = (el) => el.name
    ? `name:${el.name}${(el.type === "radio" || el.name === "deploy-target") ? ":" + el.value : ""}`
    : el.id ? `id:${el.id}` : null;
  const restore = location.hash === renderedHash && focused?.closest("#content") && focusKey(focused)
    ? { key: focusKey(focused), value: focused.value, type: focused.type, start: focused.selectionStart, end: focused.selectionEnd } : null;
  const sameHash = location.hash === renderedHash;
  const diagnosticsOpen = $(".deploy-diagnostics")?.open;
  const openDetails = sameHash ? $$("#content details").map((d) => d.open) : [];
  $("#sidebar").setAttribute("aria-label", I18n.t("主导航"));
  $("#statusbar")?.setAttribute("aria-label", I18n.t("状态栏"));
  $("#dock-pane")?.setAttribute("aria-label", I18n.t("底部工作区"));
  let settingsLabel = "";
  if (state.route === "settings") {
    if (!settingsSections().some(([key]) => key === state.settingsSection))
      state.settingsSection = "retention";
    const canonical = `#/settings/${state.settingsSection}`;
    if (location.hash !== canonical)
      location.replace(canonical);
    settingsLabel = settingsSections().find(
      ([key]) => key === state.settingsSection,
    )[1];
  }
  $("#content").dataset.page = state.route;
  $("#content").dataset.detail = state.id ? "true" : "false";
  const oldLog = $("#build-log");
  const oldScroll = oldLog?.scrollTop || 0;
  const followLog =
    !oldLog || oldLog.scrollHeight - oldScroll - oldLog.clientHeight < 16;
  const logOpen = oldLog?.closest("details").open;
  theme(state.theme);
  document.documentElement.classList.toggle("sidebar-collapsed", !!state.sidebarCollapsed);
  const isDark = document.documentElement.classList.contains("dark");
  const title = state.docker ? navItems.find((n) => n[0] === state.route)[1] : "安装 Docker";
  renderNavigation();
  const toolbar = $("#topbar");
  const structure = `${I18n.locale}:${state.docker}:${ScreenLock.isEnabled()}`;
  if (toolbar.dataset.structure !== structure) {
    toolbar.dataset.structure = structure;
    toolbar.innerHTML = I18n.html`<div class="row">
      ${ib("menu", "打开导航", "menu", `aria-controls="sidebar" aria-expanded="${$("#sidebar").classList.contains("open")}"`)}
      ${ib("panelLeft", "折叠侧栏", "sidebar-toggle", `aria-pressed="${!!state.sidebarCollapsed}"`)}
      <a class="brand" href="#/dashboard"><svg class="brand-mark" viewBox="0 0 36 36" aria-hidden="true"><rect x="5" y="9" width="11" height="18" rx="2" fill="none" stroke="currentColor" stroke-width="2"/><path d="M8 14h5M8 18h5M8 22h4" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><path class="brand-transfer" d="M17.5 18h5m-2.5-2.5L22.5 18 20 20.5" fill="none" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><rect x="24" y="8" width="8" height="20" rx="2" fill="none" stroke="currentColor" stroke-width="2"/><path d="M27 13h2" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><circle class="brand-transfer-dot" cx="28" cy="23" r="1.25"/></svg>devingPanel</a>
    </div><div class="top-actions">
      ${state.docker ? ib("eye", "原型预览选项", "preview") : ""}
      ${state.docker ? button(I18n.html`${icon("search")}<span>${I18n.t("快速跳转…")}</span><kbd>Ctrl+K</kbd>`, "command-palette", "command-trigger", "", false) : ""}
      <span class="row docker-status"><span class="dot ${state.docker ? "success" : "destructive"}" aria-hidden="true"></span><span class="docker-symbol ${state.docker ? "success" : "destructive"}" aria-hidden="true">${icon(state.docker ? "check" : "close")}</span><span class="docker-label">${state.docker ? I18n.t("本地 Docker 可用") : I18n.t("Docker 不可用")}</span></span>
      ${ScreenLock.isEnabled() ? ib("lock", "立即锁屏", "screen-lock") : ""}
      ${button(icon(isDark ? "sun" : "moon"), "theme", "ghost icon-btn", `aria-label="${I18n.t(isDark ? "切换至浅色" : "切换至深色")}" title="${I18n.t(isDark ? "切换至浅色" : "切换至深色")}"`)}
    </div>`;
    $('#topbar [data-action="menu"]').classList.add("mobile-menu");
    $('#topbar [data-action="sidebar-toggle"]').classList.add("desktop-only");
  }
  syncReleaseIndicators();
  renderDock();
  if (!state.docker) {
    $("#content").innerHTML = dockerSetup();
    document.title = `${I18n.t(title)} · devingPanel`;
    return;
  }
  const pages = {
    dashboard,
    hosts: hostsPage,
    projects: projectsPage,
    deploy: deployPage,
    containers: containersPage,
    settings: settingsPage,
  };
  if (state.view === "denied") {
    $("#content").innerHTML = head(title) + permissionDenied();
  } else {
    $("#content").innerHTML = pages[state.route]();
    if (state.view === "loading")
      $("#content").innerHTML =
        head(title) +
        I18n.html`<div class="grid hosts-grid">${Array.from({ length: 3 }, () => '<div class="card pad stack"><div class="skeleton"></div><div class="skeleton"></div></div>').join("")}</div><div class="card">${Array.from({ length: 5 }, () => '<div class="skeleton-row"><div class="skeleton"></div></div>').join("")}</div>`;
    if (state.view === "error")
      $("#content").innerHTML =
        head(title) +
        I18n.html`<div class="card">${empty("加载失败：SSH 连接超时，请检查网络与主机地址。", "重试", "retry", "alert")}</div>`;
  }
  document.title = ScreenLock.isLocked
    ? `${I18n.t("已锁定")} · devingPanel`
    : `${settingsLabel ? I18n.t(settingsLabel) + " · " : ""}${I18n.t(title)} · devingPanel`;
  $$("#content details").forEach((d, i) => {
    if (d.classList.contains("release-log")) {
      if (oldLog) d.open = logOpen;
    } else if (d.classList.contains("deploy-diagnostics")) {
      if (diagnosticsOpen !== undefined) d.open = diagnosticsOpen;
    } else if (i < openDetails.length) d.open = openDetails[i];
  });
  const newLog = $("#build-log");
  if (newLog) newLog.scrollTop = followLog ? newLog.scrollHeight : oldScroll;
  if (restore) {
    // Values and checked state still come from the model; only focus and
    // selection are restored, so env-save clearing remains intact.
    const control = $$("#content [name],#content [id]").find((item) => focusKey(item) === restore.key);
    control?.focus({ preventScroll: true });
    if (control && restore.start !== null && ["text", "password", "search", "url", "tel"].includes(control.type)) control.setSelectionRange(restore.start, restore.end);
  }
  if (state.route === "projects" && state.id) {
    paintManifestErrors(project());
    syncProjectDraft();
  }
  if (pendingManifestFocus) {
    $$('[name]', $('#content')).find((item) => item.name === pendingManifestFocus)?.focus();
    pendingManifestFocus = "";
  }
  refreshLayout();
  if (state.route === "hosts" && !state.id) applyFilter("host");
  if (state.route === "containers" && state.id) applyFilter("container");
  if (pendingTabFocus) {
    $$('[role="tab"]', $("#content")).find((tab) => tab.dataset.action === pendingTabFocus)?.focus();
    pendingTabFocus = "";
  }
  animateChanges?.();
}
function historyTable(records, projectScoped = false) {
  if (!records.length)
    return empty("暂无发布记录", projectScoped ? "填充演示记录" : "去发布", projectScoped ? "history-demo" : "nav:deploy", "rocket");
  return table(
    [
      "时间",
      ...(!projectScoped ? ["项目"] : []),
      "发布标识",
      projectScoped ? "目标主机数" : "目标主机",
      "结果",
      "耗时",
      "操作",
    ],
    records.map((r) =>
      row([
        esc(r.time),
        ...(!projectScoped ? [esc(r.project)] : []),
        I18n.html`<span class="mono">${esc(r.tag)}</span>`,
        I18n.msg`${r.targets.length} 台`,
        badge(r.result, r.tone),
        r.duration,
        I18n.html`<div class="actions">${button("详情", `history:${r.id}`, "ghost")}${!projectScoped ? button("回滚", `rollback:${r.id}`, "ghost", state.keep === 1 ? I18n.t('disabled title="仅保留当前版本，无法回滚"') : "") : ""}</div>
        ${resourceDetails("更多发布信息", [["时间", r.time], [projectScoped ? "目标主机数" : "目标主机", I18n.msg`${r.targets.length} 台`], ["耗时", r.duration || "—"]])}`,
      ]),
    ),
  );
}
function dashboardTaskKey(d) {
  return `${d.running}:${d.paused}:${d.rows.some((row) => row.status === "待核实")}`;
}
function dashboardTaskLabel(d) {
  if (d.rows.some((row) => row.status === "待核实")) return "结果待核实";
  if (d.paused) return "已暂停";
  return "进行中";
}
function dashboard() {
  const items = state.view === "empty" ? [] : hosts;
  const projectItems = state.view === "empty" ? [] : projects;
  const records = state.view === "empty" ? [] : [...history].sort((a, b) => b.time.localeCompare(a.time));
  const notices = items.filter((h) => !h.online).map((h) =>
    I18n.html`<a class="attention-item" href="#/hosts/${h.id}">${icon("alert")}<span><strong>${esc(h.name)}</strong><small>主机离线，检查连接后再发布</small></span>${icon("chevron")}</a>`);
  // A historical failure is not an active problem after a newer release succeeds.
  const latest = new Map();
  records.forEach((r) => {
    if (!latest.has(r.projectId)) latest.set(r.projectId, r);
  });
  latest.forEach((r) => {
    if (["destructive", "warning"].includes(r.tone)) notices.push(
      button(I18n.html`${icon("alert")}<span><strong>${esc(r.project)}</strong><small>${esc(I18n.t(r.result))}</small></span>${icon("chevron")}`, `history:${r.id}`, "attention-item ghost", "", false));
  });
  const d = state.view === "empty" ? null : state.deploy;
  const onlineHosts = items.filter((h) => h.online);
  const sampled = items.filter((h) => h.refreshedAt && Number.isInteger(h.containers));
  const readyProjects = projectItems.filter((p) => projectReady(p)).length;
  const runningContainers = sampled.reduce((sum, h) => sum + h.containers, 0);
  const recentReleases = records.slice(0, 6);
  const releaseActivity = recentReleases.length
    ? I18n.html`<ol class="release-activity">${recentReleases.map((r) =>
      I18n.html`<li>
        <div class="activity-item">
          <div class="activity-title"><strong>${esc(r.project)}</strong>${badge(r.result, r.tone)}</div>
          <span class="mono activity-tag">${esc(r.tag)}</span>
          <small class="muted">${esc(r.time)} · ${esc(I18n.t(I18n.msg`${r.targets.length} 台`))} · ${esc(r.duration)}</small>
        </div>
        ${button("详情", `history:${r.id}`, "ghost", `aria-label="${esc(I18n.t(I18n.msg`详情：${r.project} · ${r.tag}`))}"`)}
      </li>`
    ).join("")}</ol>`
    : I18n.html`<p class="muted">暂无发布记录</p>`;
  const hostMetrics = I18n.html`<div class="host-overview-metrics">
    <div><span>在线主机</span><strong>${onlineHosts.length}<small> / ${items.length}</small></strong>
      <span class="muted">${items.length ? I18n.t("检测结果") : I18n.t("暂无主机")}</span></div>
    <div><span>运行容器</span>
      <strong>${sampled.length ? runningContainers : I18n.t("尚未采样")}</strong>
      <span class="muted">${sampled.length ? esc(I18n.t(I18n.msg`采样 · ${sampled.length}/${items.length} 台`)) : ""}</span></div>
  </div>`;
  const projectPanel = projectItems.length
    ? table(
        ["项目", "本地路径", "目标", "状态", "操作"],
        projectItems.slice(0, 5).map((p) =>
          row([
            I18n.html`<a href="#/projects/${p.id}"><strong>${esc(p.name)}</strong></a>`,
            I18n.html`<span class="mono truncate" title="${esc(p.path)}">${esc(p.path)}</span>`,
            I18n.msg`${p.hostIds.length} 台`,
            projectReadiness(p),
            I18n.html`<div class="actions">${button("发布", `project-deploy:${p.id}`, "ghost", !projectReady(p) ? I18n.t('disabled title="请完善 Compose、部署服务和目标主机"') : "")}</div>`,
          ]),
        ),
      )
    : I18n.html`<div class="pad muted">暂无项目，请前往项目页创建。</div>`;
  return head("总览", go("去发布", "deploy", "primary")) +
    demoBanner() +
    (notices.length ? I18n.html`<section class="attention"><div class="attention-head row between"><h2>需要处理</h2><small class="muted">${esc(I18n.t(I18n.msg`${notices.length} 项待确认`))}</small></div><div class="attention-list">${notices.slice(0, 4).join("")}</div>${notices.length > 4 ? I18n.html`<div class="attention-more"><span>${esc(I18n.t(I18n.msg`还有 ${notices.length - 4} 项，请查看主机和发布历史。`))}</span>${go("主机", "hosts", "link")}${go("发布历史", "deploy/0/history", "link")}</div>` : ""}</section>` : "") +
    (d && (d.running || d.paused) ? I18n.html`<a href="#/deploy" class="current-task" id="dashboard-task" data-state="${dashboardTaskKey(d)}"><div>${badge(dashboardTaskLabel(d), d.paused ? "warning" : "info")}<strong>${esc(d.project)}</strong><span class="mono">${esc(d.tag)}</span></div><span>继续查看${icon("chevron")}</span></a>` : "") +
    I18n.html`<div class="overview-layout"><section class="host-overview"><div class="section-head row between"><h2>主机概览</h2>${go("查看全部", "hosts", "ghost")}</div>${hostMetrics}${items.length ? I18n.html`<div class="hosts-grid host-summary-list ${items.length > 8 ? "scroll-limited" : ""}">${items.map((h) => I18n.html`<a href="#/hosts/${h.id}" class="host-summary"><div class="row between"><strong>${esc(h.name)}</strong>${badge(lastHostStatus(h), h.online ? "success" : h.refreshedAt || h.checked ? "destructive" : "")}</div><div class="row between muted"><span class="mono">${esc(h.address)}</span>${state.stage !== "p0" ? I18n.html`<small>${h.refreshedAt ? esc(I18n.t(I18n.msg`${h.containers} 容器`)) : "--"}</small>` : ""}</div>${state.stage !== "p0" ? I18n.html`<div class="host-readings"><span>CPU <b>${h.refreshedAt ? h.cpu + "%" : "--"}</b></span><span>内存 <b>${h.refreshedAt ? h.memory + "%" : "--"}</b></span><span>磁盘 <b>${h.refreshedAt ? h.disk + "%" : "--"}</b></span></div>` : I18n.html`<p class="muted">Docker ${h.online ? I18n.t("已连接") : I18n.t("不可达")}</p>`}</a>`).join("")}</div>` : empty("添加你的第一台 VPS", "添加主机", "host-new", "server")}</section><div class="overview-main"><section class="activity-section"><div class="section-head row between"><h2>最近发布</h2><a class="btn ghost" href="#/deploy/0/history" aria-label="查看全部发布历史">查看全部</a></div>${releaseActivity}</section><section class="overview-projects"><div class="section-head row between"><div><h2>项目状态</h2><small class="muted">${esc(I18n.t(I18n.msg`${readyProjects} 个就绪`))} / ${projectItems.length}</small></div>${go("全部项目", "projects", "ghost")}</div><div class="activity-card">${projectPanel}</div></section></div></div>`;
}
function lastHostStatus(host) {
  if (host.online) return "在线";
  return host.refreshedAt || host.checked ? "离线" : "尚未检测";
}
function hostBadge(host) {
  const missing = state.previewDockerMissing && host.id === 1;
  return badge(missing ? "Docker 未安装" : lastHostStatus(host),
    missing ? "warning" : host.online ? "success" : "destructive");
}
function hostFacts(host) {
  const available = !!host.refreshedAt;
  return [
    ["用户", host.user],
    ["分组", host.group],
    ...(state.stage !== "p0" ? [["容器数", available ? host.containers : "--"]] : []),
    ...["cpu", "memory", "disk"].map((key, index) => [["CPU", "内存", "磁盘"][index], available ? `${host[key]}%` : "--"]),
    ["最近连接", host.refreshedAt || I18n.t("尚无成功连接")],
  ];
}
function hostMenuItems(id) {
  return [
    go("详情", `hosts/${id}`, "ghost"),
    button("连接", `host-connect:${id}`, "ghost"),
    button("编辑", `host-edit:${id}`, "ghost"),
    button("复制", `host-copy:${id}`, "ghost"),
    button("删除", `host-delete:${id}`, "ghost destructive"),
  ];
}
function hostsPage() {
  if (state.id) return hostDetail();
  const q = state.hostQuery.trim().toLowerCase();
  const items =
    state.view === "empty"
      ? []
      : hosts.filter((h) => state.group === "all" || h.group === state.group);
  const visibleCount = items.filter((h) => matchesHost(h, q)).length;
  return (
    head("主机", button("添加主机", "host-new", "primary")) +
    demoNote() +
    resourceBar(I18n.msg`共 ${visibleCount} 台主机`, I18n.html`<div class="resource-controls host-list-controls">
      ${select("host-group", [["all", "全部分组"], ...hostGroups, ...(hosts.some((host) => host.group === "未分组") ? ["未分组"] : [])], state.group, 'class="inline-select" aria-label="主机分组"')}${button("管理分组", "host-groups")}
      ${input("host-filter", state.hostQuery, 'type="search" class="inline-filter" placeholder="过滤主机名、IP 或分组…" aria-label="过滤主机"')}
    </div>`) +
    I18n.html`<section class="card resource-table host-list" aria-label="${I18n.t("主机")}">${items.length
        ? table(
            [
              "状态",
              "别名",
              "地址",
              "用户",
              "分组",
              ...(state.stage !== "p0" ? ["容器数"] : []),
              "CPU",
              "内存",
              "磁盘",
              "最近连接",
              "操作",
            ],
            items.map((h) => {
              const facts = hostFacts(h);
              return row([
                hostBadge(h),
                I18n.html`<a class="resource-name" href="#/hosts/${h.id}"><strong>${esc(h.name)}</strong></a>`,
                I18n.html`<span class="mono">${esc(h.address)}:${h.port}</span>`,
                ...facts.map(([, value]) => `<span class="host-fact">${esc(value)}</span>`),
                I18n.html`<div class="actions">${ib("refresh", "刷新主机数据", `host-refresh:${h.id}`)}${menu(hostMenuItems(h.id))}</div>
                ${resourceDetails("更多主机信息", facts, "compact-host-facts")}`,
              ], `data-context="host:${h.id}"`);
            }),
          ) + filterEmpty("host")
        : empty("还没有主机", "添加主机", "host-new", "server")
    }</section>`
  );
}

function cpuTrend(h) {
  const samples = [30, 36, 28, 62, 53, 68, 43, 55, 48, 78, 64, 70, h.cpu];
  const summary = I18n.t(I18n.msg`当前 ${h.cpu}% · 峰值 ${Math.max(...samples)}%`);
  return I18n.html`<svg class="chart" viewBox="0 0 600 200" role="img" aria-label="${esc(I18n.t(I18n.msg`CPU 使用率，近 10 分钟，演示数据。${summary}`))}">${[0, 50, 100].map((value) => `<line x1="80" y1="${170 - value * 1.5}" x2="590" y2="${170 - value * 1.5}"/><text x="2" y="${175 - value * 1.5}">${value}%</text>`).join("")}<polyline points="${samples.map((value, i) => `${80 + i * 510 / (samples.length - 1)},${170 - value * 1.5}`).join(" ")}"/></svg><div class="row between wrap muted"><small>10 分钟前 → 现在</small><small>${esc(summary)}</small></div>`;
}

function hostDetail() {
  const h = hosts.find((h) => h.id === state.id);
  if (!h) return empty("主机不存在", "返回主机列表", "nav:hosts", "server");
  const tab = state.stage === "p0" ? "info" : state.tab || "monitor";
  const missingDocker = state.previewDockerMissing && h.id === 1;
  let body;
  if (tab === "info")
    body = card(
      "基本信息",
      "SSH 连接设置和远端信息",
      I18n.html`<dl class="info-list">${[
        ["地址", h.address],
        ["SSH 端口", h.port],
        ["登录用户", h.user],
        ["认证方式", I18n.t(h.auth === "key" ? "使用凭据（演示）" : h.auth === "none" ? "无密码（演示）" : "密码（演示）")],
        ["分组", h.group],
        ["系统 / 内核", h.online ? I18n.t("Ubuntu 24.04 / Linux 6.8（演示）") : I18n.t("未检测")],
        ["Docker 版本", missingDocker ? I18n.t("未安装") : h.online ? I18n.t("27.3.1（演示）") : I18n.t("未检测")],
        ["Compose 版本", !missingDocker && h.online ? I18n.t("v2.29（演示）") : I18n.t("未检测")],
        ["架构", "linux/" + h.arch],
        ["Agent", I18n.t("无")],
      ]
        .map(
          ([k, v]) =>
            I18n.html`<div><dt>${I18n.t(k)}</dt><dd>${esc(v)}</dd></div>`,
        )
        .join("")}</dl>${missingDocker ? I18n.html`<div class="notice warning stack"><strong>SSH 已连接 · Docker 未安装</strong><p>国内推荐腾讯云 Docker CE apt 镜像；安装前需确认仓库签名，完成后重新测试。</p>${button("一键安装 Docker", "host-docker-install", "primary")}</div>` : ""}${state.previewMirrors && h.id === 1 && !missingDocker ? I18n.html`<div class="notice info stack"><strong>Docker Hub 镜像源</strong><p>已实测候选：1Panel、DaoCloud。配置时保留其他 daemon 设置；会重启 Docker，运行容器不为空则阻断。</p>${button("配置镜像源", "host-mirror-config")}</div>` : ""}`,
    );
  else if (missingDocker)
    body = I18n.html`<div class="card">${empty("Docker 未安装", "查看安装引导", "tab:info", "alert")}</div>`;
  else if (!h.online)
    body = I18n.html`<div class="card">${empty("连接已断开", "重连", `host-test:${h.id}`, "alert")}</div>`;
  else
    body = I18n.html`<div class="grid metrics metric-strip">${[
      ["CPU", h.cpu + "%", h.cpu],
      ["内存", "2.1 / 3.7 GB", h.memory],
      ["磁盘", h.disk + "%", h.disk],
      ["网络", "↑ 1.2 MB/s", null],
    ]
      .map(
        ([label, value, p]) =>
          I18n.html`<div class="metric-reading"><h3 class="muted">${I18n.t(label)}</h3><div class="stat ${p > 90 ? "destructive" : p > 80 ? "warning" : ""}">${value}</div>${p !== null ? progress(p) : "<small>↓ 300 KB/s</small>"}</div>`,
      )
      .join(
        "",
      )}</div><div class="monitor-layout ${state.stage === "p2" ? "with-trend" : ""}">${state.stage === "p2" ? editorSection("资源趋势", "近 10 分钟 · 演示数据，仅客户端在线期间采样", cpuTrend(h)) : ""}<section class="resource-section"><div class="section-head row between"><h2>运行的容器</h2><small>演示数据 · 不自动刷新</small></div>${table(
      ["名称", "镜像", "状态", "CPU", "内存", "操作"],
      containers
        .filter((c) => c.host === h.id && c.state === "running")
        .map((c) =>
          row([
            I18n.html`<a href="#/containers/${h.id}">${c.name}</a>`,
            I18n.html`<span class="mono">${c.image}</span>`,
            badge("running", "success"),
            c.cpu,
            c.memory,
            containerActions(c),
          ], `data-context="container:${c.id}"`),
        ),
    )}</section>${state.stage === "p1" ? I18n.html`<details class="monitor-trend"><summary>资源趋势</summary><small>近 10 分钟 · 演示数据，仅客户端在线期间采样</small>${cpuTrend(h)}</details>` : ""}</div>`;
  return (
    I18n.html`<div class="breadcrumb">${go("主机", "hosts", "link")}${icon("chevron")}<span>${esc(h.name)}</span></div>` +
    dataHead(
      esc(h.name),
      button("连接", `host-connect:${h.id}`, h.online ? "primary" : "") + button("测试连接", `host-test:${h.id}`) + button("编辑", `host-edit:${h.id}`) +
        (state.stage !== "p0" ? go("打开容器管理", `containers/${h.id}`, "ghost") + go("镜像管理", `containers/${h.id}/images`, "ghost") : ""),
      I18n.html`<div class="object-meta">${badge(missingDocker ? "Docker 未安装" : h.online ? "在线" : "离线", missingDocker ? "warning" : h.online ? "success" : "destructive")}<span class="mono">${esc(h.address)}:${h.port}</span><span>${esc(h.group)}</span></div>`,
    ) +
    tabs(
      [
        ...(state.stage !== "p0" ? [["monitor", "资源监控"]] : []),
        ["info", "基本信息"],
      ],
      tab,
    ) +
    tabPanel(tab, body)
  );
}
function project() {
  return (
    projects.find((p) => p.id === state.id) ||
    projects.find((p) => p.id === state.selectedProject)
  );
}
function projectsPage() {
  if (state.id) return projectDetail();
  return (
    head("项目", button("导入已配置项目", "project-import") + button("新建项目", "project-new", "primary")) +
    resourceBar(I18n.msg`${I18n.t("项目")} · ${state.view === "empty" ? 0 : projects.length} 项`, I18n.html`<p class="demo-note muted">发布记录和主机状态为演示数据。</p>`) +
    I18n.html`<section class="card resource-table project-list">${
      state.view === "empty" || !projects.length
        ? empty("还没有项目", "新建项目", "project-new")
        : table(
            ["项目名", "本地路径", "绑定主机数", "最近发布", "状态", "操作"],
            projects.map((p) =>
              row([
                I18n.html`<a class="resource-name" href="#/projects/${p.id}"><strong>${esc(p.name)}</strong></a>`,
                I18n.html`<span class="mono truncate" title="${esc(p.path)}">${esc(p.path)}</span>`,
                p.hostIds.length,
                p.ready ? I18n.html`<span class="muted">2 小时前 · </span><span class="mono release-version">20261024-143200</span>` : "—",
                badge(
                  manifestDirty(p) ? "未保存" : projectReady(p) ? projectReadyLabel(p) : targetDraftFor(p).some((t) => hosts.filter((h) => h.group === t.group && h.name === t.host).length !== 1) ? "需管理员处理" : "待完善",
                  projectReady(p) && !manifestDirty(p) ? "success" : "warning",
                ),
                I18n.html`<div class="actions">${button("发布", `project-deploy:${p.id}`, "", !projectReady(p) ? I18n.t('disabled title="请完善 Compose、部署服务和目标主机"') : "")}${menu([go("编辑", `projects/${p.id}/basic`, "ghost"), button("删除", `project-delete:${p.id}`, "ghost destructive")])}</div>
                ${resourceDetails("更多项目信息", [["本地路径", p.path], ["绑定主机数", p.hostIds.length]])}`,
              ], `data-context="project:${p.id}"`),
            ),
          )
    }</section>`
  );
}
function kvRows(values = [], env = false) {
  return I18n.html`<div class="kv-list">${values.map(([k, v]) => I18n.html`<div class="kv-row">${input("key", k, 'placeholder="KEY" aria-label="变量名" class="mono"')}${input("value", v, I18n.msg`placeholder="VALUE" aria-label="变量值" ${env ? 'type="password"' : ""}`)}${env ? I18n.html`${ib("eye", "切换掩码", "reveal")}<label><input type="checkbox" name="sensitive" checked>敏感</label>` : ""}${ib("trash", "删除行", "remove-row")}</div>`).join("")}</div>${button("添加变量", env ? "env-add" : "arg-add", "ghost")}`;
}
function manifestFor(p) {
  if (!p.manifest) p.manifest = {
    tag: p.tag,
    builds: [{ service: p.service || "web", dockerfile: p.dockerfile, image: p.image, platform: p.platform, args: structuredClone(p.args) }],
    files: [...p.files],
  };
  if (!p.manifestDraft) p.manifestDraft = structuredClone(p.manifest);
  if (p.nameDraft === undefined) p.nameDraft = p.name;
  return p.manifestDraft;
}
function targetRowsFor(p) {
  return p.hostIds.map((id) => {
    const host = hosts.find((item) => item.id === id);
    return { group: host?.group || "", host: host?.name || "" };
  });
}
function targetDraftFor(p) {
  if (!p.targetDraft) p.targetDraft = targetRowsFor(p);
  return p.targetDraft;
}
function targetIdsFor(p) {
  const targets = targetDraftFor(p);
  if (targets.length > 100) throw new Error("目标主机不能超过 100 台。");
  if (new Set(targets.map((target) => target.group)).size > 1) throw new Error("目标主机必须属于同一分组。");
  const ids = targets.map((target) => {
    const matches = hosts.filter((host) => host.group === target.group && host.name === target.host);
    if (matches.length !== 1) throw new Error("目标主机缺失或名称不唯一；请先由管理员处理。");
    return matches[0].id;
  });
  if (new Set(ids).size !== ids.length || state.previewYamlError) throw new Error("目标主机重复或缺失；请先由管理员处理。");
  return ids;
}
function commitTargets(p, ids) {
  p.hostIds = [...ids];
  p.targetDraft = targetRowsFor(p);
  updateProjectReadiness(p);
}
function targetChangeMessage(p, nextIds) {
  const removed = p.hostIds
    .filter((id) => !nextIds.includes(id))
    .map((id) => hosts.find((h) => h.id === id)?.name || id);
  const base = "目标绑定已变更；取消绑定的主机专属环境变量可能被清理，请核对目标顺序与主机身份。";
  if (!removed.length) return I18n.t(base);
  return I18n.t(base) + " " + I18n.t("将取消绑定：") + esc(removed.join("、")) + "。";
}
function useManifest(p, loaded, directory) {
  p.directoryHandle = directory;
  p.path = directory.name;
  p.manifestSource = loaded.source;
  p.manifestName = loaded.name;
  p.name = loaded.name;
  p.nameDraft = loaded.name;
  p.manifestErrors = [];
  p.manifest = loaded.manifest;
  p.manifestDraft = structuredClone(loaded.manifest);
  p.files = [...loaded.manifest.files];
  const first = loaded.manifest.builds[0];
  Object.assign(p, { tag: loaded.manifest.tag, image: first.image, service: first.service, dockerfile: first.dockerfile, platform: first.platform, args: structuredClone(first.args) });
  updateProjectReadiness(p);
}

function manifestDirty(p) {
  return (p.nameDraft !== undefined && p.nameDraft !== p.name) ||
    (p.manifestDraft && JSON.stringify(p.manifestDraft) !== JSON.stringify(p.manifest)) ||
    (p.targetDraft && JSON.stringify(p.targetDraft) !== JSON.stringify(targetRowsFor(p)));
}
function connectManifest(p, loaded, directory) {
  const draft = manifestFor(p);
  const name = p.nameDraft === p.name ? loaded.name : p.nameDraft;
  const edits = {};
  for (const key of ["tag", "builds", "files"]) {
    if (JSON.stringify(draft[key]) !== JSON.stringify(p.manifest[key]))
      edits[key] = draft[key];
  }
  useManifest(p, loaded, directory);
  Object.assign(p.manifestDraft, edits);
  p.nameDraft = name;
}
function syncProjectDraft() {
  const p = project();
  if (!p || state.route !== "projects" || !state.id) return;
  const status = $("#project-draft");
  if (status) status.hidden = !manifestDirty(p);
  const readiness = $("#project-readiness");
  if (readiness) readiness.innerHTML = projectReadiness(p);
  for (const [id, value] of [["project-build-count", manifestFor(p).builds.length], ["project-file-count", manifestFor(p).files.length], ["project-target-count", targetDraftFor(p).length]]) {
    const node = document.getElementById(id);
    if (node) node.textContent = value;
  }
  $$('[data-action="manifest-save"], [data-action="manifest-save-all"]').forEach((button) => {
    button.disabled = deployLocked() || !!p.manifestSaving || !p.directoryHandle;
    button.setAttribute("aria-busy", String(!!p.manifestSaving));
  });
  $$('[data-action="manifest-connect"], [data-action="manifest-discard"], [data-action="target-save"], [data-action="env-save"]').forEach((button) => {
    button.disabled = deployLocked() || !!p.manifestSaving;
  });
  const deploy = $(`[data-action="project-deploy:${p.id}"]`);
  if (deploy) deploy.disabled = !projectReady(p);
}
function paintManifestErrors(p) {
  const summary = $("#manifest-errors");
  if (!summary || !p) return;
  $$(".field-error", $("#content")).forEach((error) => error.remove());
  $$('[aria-invalid="true"]', $("#content")).forEach((control) => {
    control.removeAttribute("aria-invalid");
    control.removeAttribute("aria-describedby");
  });
  const issues = p.manifestErrors || [];
  summary.hidden = !issues.length;
  summary.innerHTML = issues.length ? `<strong>${I18n.t("请修正以下问题后重试")}</strong><ul>${issues.map((issue) => `<li>${esc(I18n.t(issue.message))}</li>`).join("")}</ul>` : "";
  issues.forEach((issue, index) => {
    const control = $$('[name]', $('#content')).find((item) => item.name === issue.field);
    if (!control) return;
    control.setAttribute("aria-invalid", "true");
    const error = document.createElement("small");
    error.id = `manifest-error-${index}`;
    error.className = "field-error destructive";
    error.textContent = I18n.t(issue.message);
    control.setAttribute("aria-describedby", [control.getAttribute("aria-describedby"), error.id].filter(Boolean).join(" "));
    control.insertAdjacentElement("afterend", error);
  });
}
function showManifestErrors(p, issues) {
  p.manifestErrors = issues;
  if (state.route !== "projects" || state.id !== p.id) return;
  const first = issues[0];
  const control = $$('[name]', $('#content')).find((item) => item.name === first.field);
  // Keep DOM-only environment values intact when Save all finds an error on another tab.
  if (!control && state.tab !== "env" && first.tab && first.tab !== state.tab) {
    pendingManifestFocus = first.field;
    location.hash = `#/projects/${p.id}/${first.tab}`;
  } else {
    paintManifestErrors(p);
    if (control) control.focus();
    else { $('#manifest-errors').tabIndex = -1; $('#manifest-errors').focus(); }
  }
}
function validateManifest(p, name, m) {
  const issues = [];
  const add = (field, tab, message) => issues.push({ field, tab, message });
  if (!name || projects.some((item) => item !== p && item.name === name)) add("manifest-name", "basic", "项目名为空或已存在。");
  if (!m.tag.trim()) add("manifest-tag", "build", "Tag 规则不能为空。");
  if (!m.builds.length || m.builds.length > 30) add("manifest-tag", "build", "请配置 1–30 个构建服务。");
  const services = new Set(), variables = new Set();
  m.builds.forEach((build, i) => {
    const service = build.service;
    const variable = service.toUpperCase().replace(/-/g, "_");
    if (!/^[A-Za-z][A-Za-z0-9_-]*$/.test(service) || services.has(service) || variables.has(variable)) add(`manifest-service-${i}`, "build", I18n.msg`构建 ${i + 1}：服务名须以字母开头，且服务名和生成的镜像变量名不能重复。`);
    services.add(service); variables.add(variable);
    if (!build.image.trim()) add(`manifest-image-${i}`, "build", I18n.msg`构建 ${i + 1}：请填写镜像名。`);
    if (!build.dockerfile || /[\\:]/.test(build.dockerfile) || build.dockerfile.startsWith("/") || build.dockerfile.split("/").some((part) => !part || part === "." || part === "..")) add(`manifest-dockerfile-${i}`, "build", I18n.msg`构建 ${i + 1}：请填写项目内的 Dockerfile 相对路径。`);
    const keys = new Set();
    build.args.forEach(([key, value], j) => {
      if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) add(`manifest-arg-key-${i}-${j}`, "build", "参数名须以字母或下划线开头，只能包含字母、数字和下划线。");
      else if (keys.has(key)) add(`manifest-arg-key-${i}-${j}`, "build", "同一构建内的参数名不能重复。");
      keys.add(key);
      if (p.restoreNeedsReview && key && !value) add(`manifest-arg-value-${i}-${j}`, "build", "请补齐导入后清空的构建参数值，或明确删除不需要的参数。");
    });
  });
  if (!m.files.length || m.files.length > 30) add("manifest-file-0", "compose", "请配置 1–30 个 Compose 文件。");
  const files = new Set();
  m.files.forEach((file, i) => {
    if (!/\.ya?ml$/i.test(file) || /[\\:]/.test(file) || file.startsWith("/") || file.split("/").some((part) => !part || part === "." || part === "..") || (i === 0 && file.includes("/")) || files.has(file)) add(`manifest-file-${i}`, "compose", "Compose 文件路径无效或重复；请使用项目内相对路径，首个文件须位于项目根目录。");
    files.add(file);
  });
  if (!p.directoryHandle) add("path", "basic", "请在基本信息选择本地代码目录。");
  return issues;
}
async function commitManifest(p) {
  const pending = p.pendingManifestSave;
  if (!pending || p.manifestSaving) return;
  const { m, name, targetIds } = pending;
  const directory = p.directoryHandle;
  const route = location.hash;
  p.manifestSaving = true;
  close();
  syncProjectDraft();
  try {
    const source = await ManifestIO.save(directory, p.manifestSource, name, m);
    // Inputs remain editable during disk I/O. Preserve the latest drafts, including later edits.
    const draft = structuredClone(manifestFor(p));
    const draftName = p.nameDraft;
    const targets = structuredClone(targetDraftFor(p));
    p.restoreNeedsReview = false;
    useManifest(p, { name, manifest: structuredClone(m), source }, directory);
    p.manifestDraft = draft;
    p.nameDraft = draftName.trim() === name ? name : draftName;
    if (targetIds) commitTargets(p, targetIds);
    p.targetDraft = targets;
    if (location.hash === route) {
      const envForm = $("#env-form");
      render();
      if (envForm) $("#env-form")?.replaceWith(envForm);
    }
    toast(pending.sourceTab === "env" ? "YAML 配置已保存；环境变量值未保存。" : "已写入项目目录中的 devingpanel.yaml。", { tone: "success" });
  } catch (error) {
    const message = error.message || "保存项目配置失败。";
    showManifestErrors(p, [{ field: error.manifestField || "", tab: error.manifestTab || "", message }]);
    toast(message, true);
  } finally {
    p.manifestSaving = false;
    delete p.pendingManifestSave;
    syncProjectDraft();
  }
}

function manifestTagField(tag) {
  return I18n.html`<div class="manifest-tag-rule">
    ${field("Tag 规则", input("manifest-tag", tag, 'class="mono" aria-describedby="manifest-tag-help"'))}
    <div id="manifest-tag-help" class="muted">
      <div>{timestamp} 是默认规则。没有 Git 仓库时也能按发布时间生成标签。</div>
      <div>{git-sha} 使用当前 Git 提交号。同一提交再次发布时，可复用同名本机镜像。</div>
      <div>{git-sha}-{timestamp} 保留提交号，并按发布时间生成新标签。想重新构建同一提交时用这条规则。</div>
    </div>
  </div>`;
}

function manifestEditor(p, tab) {
  const m = manifestFor(p);
  if (tab === "basic") {
    const status = p.directoryHandle ? p.manifestSource === null ? "目录中尚无 devingpanel.yaml，保存时创建" : "已读取 devingpanel.yaml" : "尚未授权本地代码目录";
    return editorSection("基本信息", "", I18n.html`<div class="stack">${field("项目名", input("manifest-name", p.nameDraft, 'required'))}<div class="directory-field"><label for="local-directory">${I18n.t("本地代码目录")}</label><div class="row">${input("path", p.directoryHandle?.name || p.path, 'id="local-directory" readonly class="mono grow"')}${button("选择目录", "manifest-connect")}</div><small class="muted">${I18n.t(status)}</small></div></div>`);
  }
  if (tab === "build") return editorSection("构建配置", "多个服务共用项目根目录作为构建上下文。", I18n.html`<div class="stack">${p.restoreNeedsReview ? I18n.t('<div class="notice warning">该项目来自配置备份。请核对本地路径和 Compose 文件、补齐构建参数值，再保存确认；连接凭据和环境变量需重新配置。</div>') : ""}${m.builds.length > 1 ? I18n.t('<div class="notice warning">多构建页面仅供流程评审；当前原型发布动画只模拟单构建，开始发布已禁用。</div>') : ""}${manifestTagField(m.tag)}${m.builds.map((b, i) => I18n.html`<div class="manifest-item"><div class="row between"><h3>${I18n.t(I18n.msg`构建 ${i + 1}`)}</h3><div class="actions">${ib("up", "上移", `manifest-build-up:${i}`, i === 0 ? "disabled" : "")}${ib("down", "下移", `manifest-build-down:${i}`, i === m.builds.length - 1 ? "disabled" : "")}${ib("trash", "删除构建", `manifest-build-remove:${i}`, m.builds.length === 1 ? "disabled" : "")}</div></div><div class="form-grid">${field("构建服务", input(`manifest-service-${i}`, b.service, 'class="mono"'))}${field("Dockerfile", input(`manifest-dockerfile-${i}`, b.dockerfile, 'class="mono"'))}${field("镜像名", input(`manifest-image-${i}`, b.image, 'class="mono"'))}${field("目标平台", select(`manifest-platform-${i}`, [["auto", "按主机自动（默认）"], "linux/amd64", "linux/arm64"], b.platform))}</div><div><h3>Build args</h3>${(b.args || []).map(([key, value], j) => I18n.html`<div class="kv-row">${input(`manifest-arg-key-${i}-${j}`, key, I18n.msg`placeholder="KEY" class="mono" aria-label="${esc(I18n.t(I18n.msg`构建 ${i + 1} 参数 ${j + 1} 名称`))}"`)}${input(`manifest-arg-value-${i}-${j}`, value, I18n.msg`placeholder="VALUE" aria-label="${esc(I18n.t(I18n.msg`构建 ${i + 1} 参数 ${j + 1} 值`))}"`)}${ib("trash", "删除行", `manifest-arg-remove:${i}:${j}`)}</div>`).join("")}${button("添加参数", `manifest-arg-add:${i}`)}</div></div>`).join("")}${button("添加构建", "manifest-build-add")}<div class="notice muted">构建参数会以明文写入项目文件。请勿填写密码或令牌。</div></div>`);
  if (tab === "compose") return editorSection("Compose", "按列表顺序合并；首个文件必须位于项目根目录。", I18n.html`<div class="stack">${m.files.map((file, i) => I18n.html`<div class="file-row"><span>${i + 1}.</span>${input(`manifest-file-${i}`, file, I18n.msg`class="mono grow" aria-label="${esc(I18n.t(I18n.msg`Compose 文件 ${i + 1}`))}"`)}${ib("up", "上移", `manifest-file-up:${i}`, i === 0 ? "disabled" : "")}${ib("down", "下移", `manifest-file-down:${i}`, i === m.files.length - 1 ? "disabled" : "")}${ib("trash", "移除", `manifest-file-remove:${i}`)}</div>`).join("")}${button("添加 Compose 文件", "manifest-file-add")}${m.files[0]?.includes("/") || m.files[0]?.includes("\\") ? I18n.t('<div class="notice warning">首个 Compose 文件必须位于项目根目录。</div>') : ""}<div class="notice muted">${I18n.t("桌面端保存时会按构建服务的镜像名创建缺失的 Compose 文件。发布时自动应用本次构建标签。")}</div></div>`);
  if (tab === "targets") {
    const targets = targetDraftFor(p);
    const suggestions = (id, values) => `<datalist id="${id}">${[...new Set(values)].map(value => `<option value="${esc(value)}"></option>`).join("")}</datalist>`;
    return editorSection("目标主机", "按本地绑定顺序发布；组名和别名须在本机唯一匹配。", I18n.html`<div class="stack">${suggestions("target-groups", hosts.map(h => h.group))}${suggestions("target-aliases", hosts.map(h => h.name))}${targets.map((target, i) => I18n.html`<div class="manifest-target"><span>${i + 1}.</span>${field("主机组", input(`manifest-group-${i}`, target.group, 'list="target-groups"'))}${field("主机别名", input(`manifest-host-${i}`, target.host, 'list="target-aliases"'))}${ib("up", "上移", `manifest-target-up:${i}`, i === 0 ? "disabled" : "")}${ib("down", "下移", `manifest-target-down:${i}`, i === targets.length - 1 ? "disabled" : "")}${ib("trash", "移除", `manifest-target-remove:${i}`)}</div>`).join("")}${button("添加目标", "manifest-target-add")}${targets.some((t) => hosts.filter((h) => h.group === t.group && h.name === t.host).length !== 1) || state.previewYamlError ? I18n.t('<div class="notice warning">目标主机缺失或名称不唯一；需管理员先配置主机和可信指纹，发布保持禁用。</div>') : ""}<div class="notice muted">目标绑定不写入 devingpanel.yaml。原型保存后仅在当前会话有效；正式客户端写入本机 SQLite。</div></div>`);
  }
  return "";
}
function projectSaveBar(p, tab) {
  const hasDirectory = !!p.directoryHandle;
  const locked = deployLocked();
  const actions = {
    env: ["校验变量名", "env-save", "校验后清空变量值。"],
    targets: ["保存本机绑定", "target-save", "主机绑定保存到本机。"],
  };
  const [label, action, scope] = actions[tab] || ["保存", "manifest-save", "写入当前页的 YAML 配置。"];
  const directoryRequired = !hasDirectory && action === "manifest-save";
  const directoryBlocked = 'disabled title="请在基本信息选择本地代码目录"';
  return I18n.html`<footer class="project-save-bar" aria-label="${I18n.t("保存")}">
    <div class="project-save-status">
      <div id="project-draft" class="row draft-status" hidden>
        ${badge("未保存", "warning")}
        ${button("放弃修改", "manifest-discard", "ghost")}
      </div>
      ${!hasDirectory ? I18n.html`<div class="project-directory-status">
        <small>保存 YAML 前请授权目录。</small>
        ${tab !== "basic" ? button("选择目录", "manifest-connect", "link directory-recovery") : ""}
      </div>` : ""}
      <div class="project-save-scopes">
        ${locked ? I18n.html`<small>发布相关操作进行中，配置暂时只读。</small>` : ""}
        ${directoryRequired ? "" : I18n.html`<small id="project-save-scope">${I18n.t(scope)} ${I18n.t("Ctrl+S 执行当前页主操作。")}</small>`}
        ${hasDirectory ? I18n.html`<small id="project-save-all-scope">${I18n.t("全部保存包含 YAML 和本机绑定。")}${tab === "env" ? " " + I18n.t("环境变量请在对应页单独保存。") : ""}</small>` : ""}
      </div>
    </div>
    <div class="actions">
      ${button(label, action, "primary", locked ? "disabled" : directoryRequired ? directoryBlocked : 'aria-describedby="project-save-scope"')}
      ${button("全部保存", "manifest-save-all", "", locked ? "disabled" : hasDirectory ? 'aria-describedby="project-save-all-scope"' : directoryBlocked)}
    </div>
  </footer>`;
}

function projectDetail() {
  const p = projects.find((p) => p.id === state.id);
  if (!p) return empty("项目不存在", "返回项目列表", "nav:projects");
  const tab = state.tab || "build";
  let body = "";
  if (tab === "env")
    body = editorSection(
      "环境变量",
      "主机专属值覆盖项目通用值；原型只校验输入，不保存变量值。",
      I18n.html`<form id="env-form" class="stack">${field("配置范围", select("env-scope", [["common", "项目通用"], ...p.hostIds.map((id) => [id, hosts.find((h) => h.id === id)?.name || id])], "common"))}<div id="env-rows">${kvRows([], true)}</div><div class="notice muted">${I18n.t("发布流程会自动填写保留键 DEVINGPANEL_IMAGE_服务名。桌面端在目标主机的发布版本目录生成 .env，权限为 600，仅文件所有者可读写。")}</div></form>`,
    );
  if (tab === "history") {
    const records = history.filter((h) => h.projectId === p.id);
    const lastPage = Math.max(0, Math.ceil(records.length / 20) - 1);
    state.historyPage = Math.min(state.historyPage, lastPage);
    body = demoNote() + I18n.html`<section class="card resource-table history-list" data-project-scoped aria-label="${I18n.t("项目发布历史")}">${historyTable(
      records.slice(state.historyPage * 20, (state.historyPage + 1) * 20),
      true,
    )}<div class="table-foot"><small>每页 20 条 · 共 ${records.length} 条 · 第 ${state.historyPage + 1} / ${lastPage + 1} 页</small><div class="actions">${button("上一页", "history-prev", "", state.historyPage === 0 ? "disabled" : "")}${button("下一页", "history-next", "", state.historyPage === lastPage ? "disabled" : "")}</div></div></section>`;
  }
  if (["basic", "build", "compose", "targets"].includes(tab)) body = manifestEditor(p, tab);
  const m = manifestFor(p);
  return (
    I18n.html`<div class="breadcrumb">${go("项目", "projects", "link")}${icon("chevron")}<span>${esc(p.name)}</span></div>` +
    dataHead(
      esc(p.name),
      button(
        "发布",
        `project-deploy:${p.id}`,
        "primary",
        !projectReady(p) ? 'disabled title="请保存并核对项目配置"' : "",
      ),
      I18n.html`<div class="object-meta"><span class="mono">${esc(p.path)}</span><span id="project-readiness">${projectReadiness(p)}</span></div>`,
    ) +
    tabs(
      [
        ["basic", "基本信息"],
        ["build", "构建配置"],
        ["compose", "Compose"],
        ["env", "环境变量"],
        ["targets", "目标主机"],
        ["history", "发布历史"],
      ],
      tab,
    ) + I18n.html`<div id="manifest-errors" class="notice destructive stack" role="alert" hidden></div>` +
    tabPanel(tab, tab === "history" ? body : I18n.html`<div class="project-workspace"><div class="project-editor">${body}</div><aside class="project-context" aria-label="配置摘要"><h2>配置摘要</h2><dl class="summary-list"><div><dt>项目文件</dt><dd>${p.directoryHandle ? p.manifestSource === null ? I18n.t("待创建") : I18n.t("已读取") : go("选择目录", `projects/${p.id}/basic`, "link")}</dd></div><div><dt>构建服务</dt><dd id="project-build-count">${m.builds.length}</dd></div><div><dt>Compose 文件</dt><dd id="project-file-count">${m.files.length}</dd></div><div><dt>目标主机</dt><dd id="project-target-count">${targetDraftFor(p).length}</dd></div></dl><p class="muted">发布前请保存配置并核对目标主机。</p>${go("核对目标绑定", `projects/${p.id}/targets`, "link")}</aside></div>${projectSaveBar(p, tab)}`)
  );
}
function deployRowActions(r, i, d) {
  if (r.status === "待核实")
    return I18n.html`<div class="actions">${button("重新核实状态", `deploy-verify:${i}`, "", 'title="演示：重新连接远端并核实容器状态"')}</div>`;
  if (r.status !== "失败") return I18n.html`<div class="actions">—</div>`;
  return I18n.html`<div class="actions">
    ${!d.stopping ? button("重试该主机", `deploy-retry:${i}`, "primary") : ""}
    ${!d.stopping ? I18n.html`<span role="group" aria-label="跳过此台">${button("跳过此台继续", `deploy-skip:${i}`, "ghost", 'title="跳过此台并继续其余任务，8 秒内可撤销"')}</span>` : ""}
    ${button("查看原因", `deploy-reason:${i}`, "ghost")}
  </div>`;
}
function deployPage() {
  const tab = state.tab || "execute";
  const prefix = head("发布") + tabs([["execute", "执行"], ["history", "历史"]], tab);
  if (tab === "history")
    return prefix + tabPanel(tab, demoNote() + I18n.html`<section class="card resource-table history-list">${historyTable(state.view === "empty" ? [] : history)}</section>`);
  if (!projects.length || state.view === "empty")
    return prefix + tabPanel(tab, I18n.html`<div class="card">${empty("还没有可发布的项目", "新建项目", "project-new")}</div>`);
  const d = state.deploy;
  if (!d && !projects.some((p) => p.id === state.selectedProject)) {
    state.selectedProject = projects[0].id;
    state.selectedHosts = [];
    state.adjustingTargets = false;
    state.releaseStep = 1;
    state.parallel = 1;
    state.releaseReview = null;
  }
  const locked = deployLocked();
  const step = d ? 3 : state.releaseStep;
  const steps = ["选择项目", "确认发布", "执行结果"];
  const stepLabels = I18n.locale === "en" ? [steps[0], "确认", "结果"] : steps;
  return (
    prefix + tabPanel(tab, I18n.html`<p class="demo-note muted">原型演示 · 不连接真实 VPS</p>
      <ol class="release-steps" aria-label="发布步骤">
        ${stepLabels.map((label, index) => I18n.html`<li ${step === index + 1 ? 'aria-current="step"' : ""} ${step > index + 1 ? "data-complete" : ""}>
          <span aria-hidden="true">${index + 1}</span>${I18n.t(label)}
        </li>`).join("")}
      </ol>` +
    (d ? releaseRun(d, locked) : releasePreparation(step, steps[step - 1])))
  );
}

function releasePreparation(step, title) {
  const p = projects.find((p) => p.id === state.selectedProject) || projects[0];
  const targets = selectedDeployHosts(p);
  const scope = releaseScope(p, targets);
  const hasOnlineTarget = hosts.some((h) => h.online && p.hostIds.includes(h.id));
  const ready = projectReady(p);
  const hasTargets = targets.length > 0;
  if (step !== 2) state.releaseReview = null;
  else if (state.releaseReview?.projectId !== p.id || state.releaseReview.template !== p.tag)
    state.releaseReview = { projectId: p.id, template: p.tag, tag: releaseTag(p) };
  const tag = state.releaseReview?.tag ?? releaseTag(p);
  const issue = step === 2 && ready ? releaseIssue(p, targets, tag) : "";
  state.parallel = Math.min(state.parallel, targets.length || 1);
  const source = I18n.t(p.manifest ? "项目版本标签模板" : "Git 提交号");
  let content;
  if (step === 1) {
    content = I18n.html`<div class="release-inputs">
      ${field("项目", select("deploy-project", projects.map((p) => [p.id, p.name]), p.id))}
      <div class="release-version-preview">
        <span id="release-tag-label">发布标识</span>
        <output id="release-tag" class="mono" aria-labelledby="release-tag-label">${esc(tag)}</output>
        <small>${I18n.t(I18n.msg`由 ${source} 生成`)}</small>
      </div>
    </div>`;
  } else if (state.adjustingTargets) {
    const parallelOptions = Array.from({ length: Math.max(1, targets.length) }, (_, i) => String(i + 1));
    content = I18n.html`<div class="release-target-picker">
      ${ready && !hasOnlineTarget ? I18n.html`<div class="config-blocked">
        <span role="status">当前没有在线的目标主机。请检查主机连接后返回发布。</span>
        ${go("查看主机", "hosts", "link")}
      </div>` : ""}
      <div class="release-target-controls">
        <p class="muted">${I18n.t(I18n.msg`已选 ${targets.length} 台`)}</p>
        ${field("并行度", select("parallel", parallelOptions, state.parallel, hasTargets && hasOnlineTarget ? "" : "disabled"))}
      </div>
      ${targetChips(p.hostIds, targets)}
      ${p.hostIds.length > 1 ? button("按绑定顺序选择全部主机", "deploy-select-all", "ghost") : ""}
    </div>`;
  } else {
    const images = [...new Set(targets.map((id) => releaseImage(p, tag, hosts.find((h) => h.id === id).arch)))];
    content = I18n.html`<div class="release-review">
      <section class="release-review-summary">
        <h3>项目与版本</h3>
        <dl class="release-review-facts">
          <div><dt>项目</dt><dd>${esc(p.name)}</dd></div>
          <div><dt>部署服务</dt><dd>${esc(manifestFor(p).builds.map((build) => build.service).join(" / "))}</dd></div>
          <div class="release-review-wide">
            <dt id="release-tag-label">发布标识</dt>
            <dd><output id="release-tag" class="mono" aria-labelledby="release-tag-label">${esc(tag)}</output>
              <small class="muted">${I18n.t(I18n.msg`由 ${source} 生成`)}</small>
            </dd>
          </div>
          <div class="release-review-wide release-review-images"><dt>镜像</dt><dd>${images.map((image) => I18n.html`<div><code>${esc(image)}</code>${demoReleaseImages.has(image) ? I18n.html`<small class="muted">复用本机镜像，跳过构建</small>` : ""}</div>`).join("")}</dd></div>
        </dl>
      </section>
      <section class="release-plan">
        <h3>${I18n.t(I18n.msg`本次发布到 ${targets.length} 台主机`)}</h3>
        ${targetChips(targets)}
        <dl class="release-review-facts">
          <div><dt>传输方式</dt><dd>${state.registry ? "Registry push / pull" : "SSH save / SFTP / load"}</dd></div>
          <div><dt>并行度</dt><dd>${state.parallel}</dd></div>
        </dl>
      </section>
    </div>
    <p class="release-review-note muted">发布会更新远端服务。启动前保留目标主机最近 7 个历史 Compose 项目，清理符合条件的旧网络、容器及其可写层。镜像和卷会保留。</p>`;
  }
  const canStart = ready && !issue && !state.adjustingTargets;
  return I18n.html`<section class="release-workspace" data-step="${step}" aria-labelledby="release-step-title">
    <h2 id="release-step-title" tabindex="-1">${I18n.t(step === 1 ? "项目与版本" : title)}</h2>
    ${issue && !state.adjustingTargets ? I18n.html`<p class="notice warning release-review-issue" id="release-issue" role="status">${esc(I18n.t(issue))}</p>` : ""}
    ${step > 1 ? releaseScopeNotice(scope) : ""}
    ${content}
    ${!ready ? I18n.html`<div class="config-blocked" role="status">
      <span>项目配置尚未就绪，请完善 Compose、部署服务和目标主机后保存。</span>
      ${go("去配置项目", `projects/${p.id}/basic`, "link")}
    </div>` : ""}
    ${ready && step === 2 && !hasOnlineTarget && !state.adjustingTargets ? go("查看主机", "hosts", "link") : ""}
    <div class="actions release-step-actions">
      ${step === 2 ? button("上一步", "deploy-step:1", "ghost") : ""}
      ${step === 2 && p.hostIds.length
        ? button(state.adjustingTargets ? "完成调整" : "调整目标", "deploy-adjust-targets", "ghost")
        : ""}
      ${step === 1 ? button("下一步", "deploy-step:2", "primary", ready ? "" : "disabled")
        : state.adjustingTargets ? ""
        : button("开始发布", "deploy-start", "primary", canStart ? "" : issue ? 'disabled aria-describedby="release-issue"' : "disabled")}
    </div>
  </section>`;
}

function releaseStatus(d) {
  const status = d.paused ? "已暂停" : d.running ? "进行中" : d.result;
  const tone = d.paused ? "warning" : d.running ? "info" : d.tone;
  return badge(status, tone);
}
function releaseRowCells(r) {
  return [
    badge(r.status, r.tone),
    esc(I18n.t(r.phase)),
    r.status === "传输中" ? I18n.html`<div aria-label="${I18n.t("镜像归档上传进度")}">${progress(r.percent, "info")}<small>${r.percent}%</small></div>` : "—",
    esc(r.elapsed || "—"),
  ];
}
function releaseRun(d, locked) {
  return I18n.html`<section class="release-targets" aria-labelledby="release-run-title">
    <div class="release-run-summary">
      <div class="release-run-head">
        <div>
          <h2 id="release-run-title" tabindex="-1">${esc(d.project)}</h2>
          <span class="mono muted">${esc(d.tag)}</span>
        </div>
        <div class="actions">
          <span id="release-status">${releaseStatus(d)}</span>
          ${button("终止", "deploy-stop", "ghost danger-quiet", locked && !d.stopping ? "" : "hidden")}
        </div>
      </div>
      <p class="release-message ${d.tone || ""}" role="status">${esc(I18n.t(String(d.message)))}</p>
    </div>
    ${releaseScopeNotice(d.scope)}
    <div id="release-impact">${deployImpactSummary(d)}</div>
    ${table(["顺序", "主机", "状态", "阶段", "进度", "耗时"], d.rows.map((r, i) => row([
      i + 1,
      I18n.html`<strong>${esc(r.name)}</strong><small class="muted release-host-arch">${esc(r.arch)}</small>`,
      ...releaseRowCells(r).map((markup) => `<div class="release-cell">${markup}</div>`),
    ])))}
    <details class="release-log">
      <summary>构建日志</summary>
      <div class="row between"><small>演示日志 · 桌面端也可保存为文本文件</small>${button("复制日志", "copy-log", "ghost")}</div>
      <pre class="log" id="build-log" tabindex="0" translate="no">${esc(d.logs.join("\n"))}</pre>
    </details>
    <div class="actions release-step-actions" id="release-next" ${locked ? "hidden" : ""}>${button("准备下一次发布", "deploy-new", "primary")}</div>
  </section>`;
}

const demoDanglingImage = "a4e9d6310c82";
const unusedDemoImages = [
  ["worker:old", "96 MB", "7 天前", "未使用"],
  ["registry:3", "52.1 MB", "1 天前", "未使用"],
];
function selectedImageTags() {
  return $$('.image-list input[name="image-tag"]:checked').map((input) => input.value);
}
function imageSelectionBar(hostId) {
  if (unusedDemoImages.every(([ref]) => state.imagesRemoved.includes(hostId + ref))) return "";
  return I18n.html`<div class="row image-selection"><label class="row"><input name="image-all" type="checkbox">全选未使用镜像</label>${button(I18n.msg`批量删除（${0}）`, "image-batch", "destructive", "disabled")}</div>`;
}
function containersPage() {
  const id = state.id || state.containerHost;
  state.containerHost = id;
  const h = hosts.find((h) => h.id === id);
  const tab = state.tab || "containers";
  const prefix =
    head("容器", h ? button("清理所选主机磁盘", `prune:${id}`) : "") +
    I18n.html`<div class="resource-bar container-resource-bar"><div class="container-toolbar">${field(
      "主机",
      select(
        "container-host",
        hosts.map((h) => [h.id, h.name]),
        id,
      ),
    )}</div>` +
    tabs(
      [
        ["containers", "容器"],
        ["images", "镜像"],
      ],
      tab,
    ) + I18n.html`<small class="muted container-refresh-note">演示数据 · 不自动刷新</small></div>`;
  return prefix + tabPanel(tab, containerPanel(id, h, tab));
}
function containerPanel(id, h, tab) {
  if (!h || state.view === "empty")
    return (
      I18n.html`<div class="card">${empty("当前没有容器或镜像", "", "", "box")}</div>`
    );
  if (!h.online)
    return (
      I18n.html`<div class="card">${empty("主机 SSH 不可达", "重试", `host-test:${h.id}`, "alert")}</div>`
    );
  if (tab === "images")
    return (
      I18n.html`<section class="card resource-table image-list"><div class="card-head image-list-head"><div><h2>镜像</h2><p class="muted" id="image-cleanup-reason">勾选未使用的镜像可批量删除标签。没有标签的镜像可用「清理悬空镜像」处理。</p></div>${button("清理悬空镜像", "image-prune", "ghost", 'aria-describedby="image-cleanup-reason"')}</div>${imageSelectionBar(id)}${table(
        ["仓库名:tag", "大小", "创建时间", "未使用标记", "操作"],
        [
          [
            "myapp:20261024-143200-" + h.arch,
            "182 MB",
            "2 小时前",
            "当前运行，受保护",
          ],
          [
            "myapp:20261023-184000-" + h.arch,
            "180 MB",
            "1 天前",
            "保留版本，受保护",
          ],
          ...unusedDemoImages,
          [demoDanglingImage, "120 MB", "1 天前", "悬空镜像"],
        ]
          .filter((v) => !state.imagesRemoved.includes(id + v[0]))
          .map(([name, size, time, used]) =>
            row([
              used === "未使用"
                ? I18n.html`<label class="image-tag"><input type="checkbox" name="image-tag" value="${esc(name)}"><span class="mono">${esc(name)}</span></label>`
                : I18n.html`<span class="mono image-readonly">${esc(name)}</span>`,
              size,
              I18n.t(time),
              badge(used, used === "未使用" ? "warning" : "muted"),
              I18n.html`<div class="actions">${button("删除", `image-delete:${name}`, "ghost destructive", used === "未使用" ? "" : used === "悬空镜像" ? 'disabled aria-describedby="image-cleanup-reason"' : I18n.t('disabled title="受发布保留策略保护"'))}</div>`,
            ]),
          ),
      )}</section>`
    );
  const cq = state.containerQuery.trim().toLowerCase();
  const hostContainers = containers.filter((c) => c.host === id);
  if (!hostContainers.length)
    return I18n.html`<div class="card">${empty("此主机暂无容器", "", "", "box")}</div>`;
  const visibleCount = hostContainers.filter((c) => matchesContainer(c, cq)).length;
  return (
    resourceBar(I18n.msg`容器 · ${visibleCount} 项`, I18n.html`<div class="resource-controls">${input("container-filter", state.containerQuery, 'type="search" class="inline-filter" placeholder="过滤容器名、镜像或端口…" aria-label="过滤容器"')}</div>`) +
    I18n.html`<section class="card resource-table container-list">${table(
      ["名称", "状态", "镜像", "端口", "CPU", "内存", "操作"],
      hostContainers
        .map((c) =>
          row([
            button(esc(c.name), `logs:${c.id}`, "link mono container-name", "", false),
            badge(
              c.state === "running" ? "运行 3 天" : "已停止",
              c.state === "running" ? "success" : "destructive",
            ),
            I18n.html`<span class="mono">${c.image}</span>`,
            I18n.html`<span class="mono">${c.ports}</span>`,
            c.cpu,
            c.memory,
            containerActions(c) + resourceDetails("更多容器信息", [
              ["端口", c.ports], ["CPU", c.cpu], ["内存", c.memory],
            ]),
          ], `data-context="container:${c.id}"`),
        ),
    ) + filterEmpty("container")}</section>`
  );
}
function settingsPage() {
  const views = {
    retention: () =>
      card(
        "发布保留策略",
        "按项目和主机保留已完成版本；当前运行版本和可回滚版本受保护。",
        I18n.html`<div class="stack">
          ${field("已完成版本保留数", select("retention", ["1", "2", "3", "5", "10", ["custom", "自定义"]], !state.keepCustom && ["1", "2", "3", "5", "10"].includes(String(state.keep)) ? state.keep : "custom"))}
          ${state.keepCustom || !["1", "2", "3", "5", "10"].includes(String(state.keep)) ? field("自定义数量", input("retention-custom", state.keep, 'type="number" min="1" required')) : ""}
          ${state.keep === 1 ? I18n.t('<div class="notice warning">仅保留当前版本，该主机无法回滚到上一版本。</div>') : ""}
          <div class="settings-action-group">
            <label class="row"><input type="checkbox" name="auto-cleanup" aria-describedby="auto-cleanup-description" ${state.autoCleanup ? "checked" : ""}>自动清理策略（演示设置）</label>
            <small id="auto-cleanup-description">${state.autoCleanup ? I18n.t("桌面客户端运行时按日检查可清理的版本。此处仅演示开关。") : I18n.t("自动清理已关闭；可预览会话内历史材料。")}</small>
            <div class="actions">${button("预览可清理的历史镜像", "managed-clean")}</div>
          </div>
        </div>`,
      ),
    appearance: () =>
      card(
        "外观",
        "也可在顶部栏切换主题。",
        I18n.html`<div class="stack"><fieldset class="settings-theme"><legend>主题</legend><div class="settings-theme-options">${[
          ["light", "浅色"],
          ["dark", "深色"],
          ["system", "跟随系统"],
        ]
          .map(
            ([v, label]) =>
              I18n.html`<label class="row"><input type="radio" name="theme" value="${v}" ${state.theme === v ? "checked" : ""}>${I18n.t(label)}</label>`,
          )
          .join("")}</div></fieldset>${field(
          "语言",
          select(
            "language",
            [
              ["zh-CN", "简体中文"],
              ["en", "English"],
            ],
            I18n.locale,
          ),
          "语言仅影响界面；项目数据和日志保持原文。",
        )}</div>`,
      ),
    registry: () =>
      card(
        "镜像仓库（可选）",
        "不使用镜像仓库时演示 SSH 传输；启用后演示镜像推送和远端拉取。",
        I18n.html`<form id="registry-form" class="stack">${field("Registry 地址", input("registry", state.registryDraftAddress, 'placeholder="registry.example.com" class="mono"'))}<div class="form-grid">${field("用户名", input("registry-user", state.registryDraftUser, 'autocomplete="off"'))}${field("访问令牌", input("registry-token", "", 'type="password" autocomplete="off" placeholder="原型中请勿输入真实凭据"'))}</div><small>实际客户端使用系统凭据管理器；原型不保存认证信息或验证登录。</small><div class="actions">${button("测试登录（演示）", "registry-test")}${button("保存配置（演示）", "registry-save", "primary", deployLocked() ? "disabled" : "")}${state.registryConfigured ? button("移除配置", "registry-remove", "ghost destructive", deployLocked() ? "disabled" : "") : ""}</div><div class="settings-action-group"><label class="row"><input type="checkbox" name="registry-enabled" aria-describedby="registry-configuration-status" ${state.registry ? "checked" : ""} ${!state.registryConfigured || deployLocked() ? "disabled" : ""}>发布使用镜像仓库</label><small id="registry-configuration-status" aria-live="polite">${state.registryConfigured ? I18n.t("已配置（会话演示）") : I18n.t("尚未配置")}</small></div></form>`,
      ),
    alerts: () =>
      card(
        "告警",
        "仅预览 P2 告警设置；此原型不会采集数据或发送通知。",
        I18n.html`<div class="form-grid">${[
          ["cpu", "CPU"],
          ["memory", "内存"],
          ["disk", "磁盘"],
        ]
          .map(([key, label]) =>
            field(
              label + " 阈值（%）",
              input(
                "threshold-" + key,
                state.alerts[key],
                'type="number" min="1" max="100" required',
              ),
            ),
          )
          .join(
            "",
          )}${field("持续时长", select("alert-duration", ["1 分钟", "5 分钟", "10 分钟"], state.alerts.duration))}</div>`,
      ),
    backup: () => BackupUI.render(),
    environment: () =>
      card(
        "本地环境",
        "查看本机路径和 Docker 状态。原型展示示例数据。",
        I18n.html`<div class="stack"><div class="row between environment-row"><span class="environment-details"><span>Docker：</span><span class="mono environment-path" title="/usr/local/bin/docker">/usr/local/bin/docker</span>${badge(state.docker ? I18n.t("可用") : I18n.t("不可用"), state.docker ? "success" : "destructive")}</span>${button("重新检测", "docker-detect")}</div><div class="row between environment-row"><span class="mono environment-path" title="~/devingPanel/devingpanel.sqlite">~/devingPanel/devingpanel.sqlite</span>${button("打开所在文件夹", "native-folder")}</div>${field("主机数据采集间隔", select("host-collection-interval", [["10", "10 秒"], ["30", "30 秒"], ["60", "1 分钟"], ["300", "5 分钟"], ["custom", "自定义"]], state.hostCollectionCustom || ![10, 30, 60, 300].includes(state.hostCollectionIntervalSeconds) ? "custom" : state.hostCollectionIntervalSeconds), "桌面客户端在线时按此间隔采集主机数据并写入 SQLite；原型不实际采集或写入。")}${state.hostCollectionCustom || ![10, 30, 60, 300].includes(state.hostCollectionIntervalSeconds) ? field("自定义间隔（秒）", input("host-collection-custom", state.hostCollectionIntervalSeconds, 'type="number" min="10" max="3600" step="1" required')) : ""}</div>`,
      ),
    security: () =>
      card(
        "安全",
        "",
        ScreenLock.settings(),
      ),
  };
  const sections = settingsSections();
  return (
    head("设置") +
    I18n.html`<div class="settings-layout"><nav class="settings-nav" aria-label="${I18n.t("设置分类")}">${sections.map(([key, label, symbol]) => I18n.html`<a href="#/settings/${key}" class="${state.settingsSection === key ? "active" : ""}" ${state.settingsSection === key ? 'aria-current="page"' : ""}>${icon(symbol)}${I18n.t(label)}</a>`).join("")}</nav><label class="field settings-mobile">设置分类${select(
      "settings-section",
      sections.map(([key, label]) => [key, label]),
      state.settingsSection,
    )}</label><div class="settings-content">${views[state.settingsSection]()}</div></div>`
  );
}
function timestamp() {
  return new Date().toISOString().replace(/[-:T]/g, "").slice(0, 14);
}
function historyTime(date = new Date()) {
  const two = (value) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())} ${two(date.getHours())}:${two(date.getMinutes())}:${two(date.getSeconds())}`;
}
function deployLocked() {
  const d = state.deploy;
  return !!(
    d &&
    (d.running || d.paused || d.rows.some((r) => r.status === "待核实"))
  );
}
function appendCleanupLog(record, message) {
  (record.logs ??= []).push(`[演示] ${historyTime()} · ${I18n.t(message)}`);
}
function managedCleanupPreview() {
  const candidates = [];
  let protectedCount = 0;
  for (const project of projects) {
    for (const host of hosts) {
      const versions = history
        .filter((record) => record.projectId === project.id)
        .flatMap((record) => (record.rows || []).filter((entry) => entry.id === host.id && entry.materials && entry.status === "成功").map((entry) => ({ record, entry })))
        .sort((a, b) => b.record.time.localeCompare(a.record.time));
      versions.forEach(({ record, entry }, index) => {
        if (index < state.keep || containers.some((container) => container.host === host.id && container.state === "running" && container.image === entry.image)) {
          protectedCount++;
        } else if (entry.cleanup === "unknown") {
          protectedCount++;
        } else {
          candidates.push({ record, entry, host, project, eligible: host.online });
        }
      });
    }
  }
  return { candidates, protectedCount };
}
function releaseTag(p) {
  return (p.manifest ? p.tag : "{git-sha}")
    .replaceAll("{timestamp}", timestamp())
    .replaceAll("{git-sha}", "a1b2c3d");
}
function composeIssue(p) {
  if (!p.files.length) return "尚未配置 Compose 文件。";
  if (p.files[0].includes("/")) return "首个 Compose 文件必须位于项目根目录。";
  return "";
}
function groupReference(name) {
  return projects.some((project) => [...targetRowsFor(project), ...targetDraftFor(project)].some((target) => target.group === name));
}
function groupNameIssue(name, current = "") {
  if (!name) return "请输入分组名称。";
  if (Array.from(name).length > 64) return "分组名称最多 64 个字符。";
  if (name === "未分组") return "未分组是保留名称。";
  if (name !== current && hostGroups.includes(name)) return "分组名称已存在。";
  return "";
}
function manageHostGroups(editIndex = -1, draft = $('#dialog[open] [name="group-name"]')?.value || "") {
  modal("管理分组", I18n.html`<div class="stack"><form id="group-create-form" class="group-entry"><input name="group-name" value="${esc(draft)}" required maxlength="64" placeholder="${I18n.t("新分组名称")}" aria-label="${I18n.t("新分组名称")}">${button("创建分组", "group-create", "primary")}</form><div class="group-list">${hostGroups.map((name, index) => {
    const count = hosts.filter((host) => host.group === name).length;
    return I18n.html`<div class="group-row">${editIndex === index ? I18n.html`<div class="group-entry"><input name="rename-group" value="${esc(name)}" required maxlength="64" aria-label="${I18n.t("分组名称")}">${ib("check", "保存", `group-rename-save:${index}`)}${ib("close", "取消", "host-groups")}</div>` : I18n.html`<span class="grow">${esc(name)} <small>${count} ${I18n.t("台主机")}</small></span>${ib("pencil", "重命名分组", `group-rename:${index}`)}${ib("trash", "删除分组", `group-delete:${index}`)}`}</div>`;
  }).join("")}</div></div>`, button("关闭", "close"));
  if (editIndex >= 0) $('[name="rename-group"]').focus();
}
function hostForm(id = 0, copyId = 0) {
  const h = hosts.find((host) => host.id === (copyId || id));
  const editing = !!id;
  const segment = (name, options, selected) =>
    I18n.html`<div class="host-segments">${options.map(([value, label]) => I18n.html`<label><input type="radio" name="${name}" value="${value}" ${value === selected ? "checked" : ""}><span>${I18n.t(label)}</span></label>`).join("")}</div>`;
  const jumpOptions = (selected = "") => select("jump-host", [["", "选择跳板主机"], ...hosts.filter((host) => host.id !== id).map((host) => [host.id, `${host.name} (${host.user}@${host.address}:${host.port})`])], selected, 'required aria-label="跳板主机"');
  modal(
    editing ? "编辑主机" : copyId ? "复制主机" : "新建主机",
    I18n.html`<form id="host-form" class="host-form stack" data-id="${id}" data-copy-id="${copyId}">
      ${copyId ? I18n.html`<small>请为副本重新填写凭据并核对主机指纹。</small>` : ""}
      ${field("名称", input("name", copyId ? h.name + I18n.t(" 副本") : h?.name, 'placeholder="可选，默认用地址"'))}
      ${field("协议", I18n.html`<div class="host-protocol">SSH</div>`)}
      <div class="host-address-row">${field("地址 *", input("address", h?.address, 'required placeholder="主机名或 IP 地址"'))}${field("端口", input("port", h?.port || 22, 'type="number" min="1" max="65535" required'))}</div>
      ${field("认证方式", segment("auth", [["password", "密码"], ["key", "使用凭据"], ["none", "无密码"]], h?.auth || "password"))}
      ${field("用户名", input("user", h?.user || "root", "required"))}
      <div id="auth-input"></div>
      <div class="field"><label for="host-group-select">${I18n.t("分组")}</label><div class="host-group-control">${select("group", [["", "(无分组)"], ...hostGroups.map((group) => [group, group])], h?.group === "未分组" ? "" : h?.group || "", 'id="host-group-select"')}${ib("plus", "新建分组", "host-group-new")}</div><div id="new-host-group" class="group-entry" hidden><input name="new-host-group" maxlength="64" placeholder="${I18n.t("新分组名称")}" aria-label="${I18n.t("新分组名称")}">${button("创建分组", "host-group-create")}${button("取消", "host-group-new", "ghost")}</div></div>
      ${field("连接方式", segment("connection-mode", [["direct", "直接连接"], ["jump", "SSH 跳板"], ["proxy", "代理连接"]], h?.connectionMode || "direct"))}
      <div id="jump-settings" class="host-connection-panel" hidden><p class="muted">依次经过跳板主机连接到当前主机，可添加多台。</p><small>桌面端会逐台核对跳板指纹，再核对目标主机指纹。</small><div id="jump-hosts">${(h?.jumpHostIds?.length ? h.jumpHostIds : [""]).map((hostId) => I18n.html`<div class="host-jump-row">${jumpOptions(hostId)}${ib("trash", "移除跳板主机", "host-jump-remove")}</div>`).join("")}</div>${button("添加跳板主机", "host-jump-add")}</div>
      <div id="proxy-settings" class="host-connection-panel stack" hidden>${field("代理类型", select("proxy-type", [["http", "HTTP 代理"], ["socks5", "SOCKS5 代理"]], h?.proxyType || "http"))}<div class="host-address-row">${field("代理地址 *", input("proxy-address", h?.proxyAddress || "", 'placeholder="例如 127.0.0.1" required'))}${field("端口 *", input("proxy-port", h?.proxyPort || "", 'type="number" min="1" max="65535" required'))}</div><div class="host-address-row equal">${field("用户名", input("proxy-user", h?.proxyUser || "", 'placeholder="可选"'))}${field("密码", I18n.html`<span class="host-password">${input("proxy-password", "", 'type="password" autocomplete="off" placeholder="可选"')}${ib("eye", "显示或隐藏密码", "host-password-toggle")}</span>`)}</div><small>目标地址由代理服务器解析；代理不需要认证时，用户名和密码留空。</small></div>
      ${field("备注", I18n.html`<textarea name="note">${esc(h?.note || "")}</textarea>`)}
      ${editing && h.auth === "password" ? I18n.t("<small>桌面端编辑同一连接时，密码留空会保留已保存的密码。</small>") : ""}
      <small>密码只用于当前表单演示，不会保存或导出；浏览器原型不会连接主机。</small><div id="test-result" role="status"></div>
    </form>`,
    button("测试连接", "host-form-test") +
      button("取消", "close") + button(editing ? "保存" : "创建", "host-save", "primary"),
  );
  $("#dialog").classList.add("host-dialog");
  updateHostForm();
}
function hostRoute(form) {
  const data = new FormData(form);
  const mode = data.get("connection-mode");
  return JSON.stringify(mode === "jump" ? [mode, data.getAll("jump-host")] : mode === "proxy" ? [mode, data.get("proxy-type"), data.get("proxy-address")?.trim(), data.get("proxy-port"), data.get("proxy-user")?.trim()] : ["direct"]);
}
function savedHostRoute(host) {
  return JSON.stringify(host.connectionMode === "jump" ? ["jump", (host.jumpHostIds || []).map(String)] : host.connectionMode === "proxy" ? ["proxy", host.proxyType, host.proxyAddress, String(host.proxyPort), host.proxyUser] : ["direct"]);
}
function clearHostFieldError(control) {
  const errorId = control.getAttribute("aria-describedby");
  if (!errorId?.startsWith("host-field-error-")) return;
  document.getElementById(errorId)?.remove();
  control.removeAttribute("aria-describedby");
  control.removeAttribute("aria-invalid");
}
function validateHostForm(form) {
  const controls = [...form.elements].filter((control) => control.willValidate);
  controls.forEach(clearHostFieldError);
  let firstInvalid;
  controls.forEach((control, index) => {
    const missing = control.type === "text" && control.required && !control.value.trim();
    if (control.validity.valid && !missing) return;
    const message = missing || control.validity.valueMissing
      ? "请填写或选择此项。"
      : "请输入 1 到 65535 之间的整数。";
    const error = document.createElement("small");
    error.id = `host-field-error-${index}`;
    error.className = "host-field-error";
    error.textContent = I18n.t(message);
    control.insertAdjacentElement("afterend", error);
    control.setAttribute("aria-invalid", "true");
    control.setAttribute("aria-describedby", error.id);
    firstInvalid ??= control;
  });
  firstInvalid?.focus();
  return !firstInvalid;
}
function terminalMarkup(host) {
  const prompt = `${host.user}@${host.name}:~${host.user === "root" ? "#" : "$"} `;
  const welcome = `Linux demo-debian 6.12.63+deb13-amd64 #1 SMP PREEMPT_DYNAMIC Debian 6.12.63-1 x86_64\n\nThe programs included with the Debian GNU/Linux system are free software;\nthe exact distribution terms for each program are described in the\nindividual files in /usr/share/doc/*/copyright.\n\nDebian GNU/Linux comes with ABSOLUTELY NO WARRANTY, to the extent\npermitted by applicable law.\nLast login: ${new Date().toLocaleString(I18n.locale === "en" ? "en-US" : "zh-CN")}\n${I18n.t("[演示] 未建立远程 SSH 连接，命令不会执行。")}\n`;
  return I18n.html`<div class="ssh-terminal"><pre id="ssh-terminal-output" aria-live="polite">${esc(welcome)}</pre><form id="ssh-terminal-form" class="ssh-terminal-prompt" data-prompt="${esc(prompt)}"><span aria-hidden="true">${esc(prompt)}</span><span class="terminal-entry"><span class="terminal-cursor" aria-hidden="true"></span><input name="terminal-command" autocomplete="off" spellcheck="false" aria-label="${I18n.t("终端命令")}"></span></form></div>`;
}
function openHostTerminal(id) {
  const host = hosts.find((item) => item.id === id);
  if (!host) return;
  $$("details.menu[open]").forEach((menu) => (menu.open = false));
  const key = `terminal:${id}`;
  if (state.dock?.activeKey === key) state.dock.open = false;
  modal(
    "连接",
    I18n.html`${terminalMarkup(host)}<div class="terminal-foot"><span>${I18n.t("[演示] 未建立远程 SSH 连接，命令不会执行。")}</span><div class="actions">${button("停靠到底部", `dock-terminal:${id}`, "ghost")}</div></div>`,
  );
  $("#dialog").classList.add("terminal-dialog");
  $("#dialog-title")?.insertAdjacentHTML("afterend", I18n.html`<span class="terminal-host-meta mono muted">${esc(host.name)} · ${esc(host.user)}@${esc(host.address)}</span>`);
  $('[name="terminal-command"]').focus();
}
function openDockTab(type, id) {
  const key = `${type}:${id}`;
  if (!state.dock.tabs.some((t) => t.key === key)) {
    state.dock.tabs.push({ key, type, id });
  }
  state.dock.activeKey = key;
  state.dock.open = true;
  render();
}
function renderDock() {
  const pane = $("#dock-pane");
  if (!pane) return;
  if (!state.dock?.open || !state.dock.tabs.length || !state.docker) {
    pane.hidden = true;
    pane.classList.remove("expanded");
    pane.innerHTML = "";
    return;
  }
  const active = state.dock.tabs.find((t) => t.key === state.dock.activeKey) || state.dock.tabs[0];
  state.dock.activeKey = active.key;
  pane.hidden = false;
  pane.classList.toggle("expanded", !!state.dock.expanded);
  const tabsMarkup = state.dock.tabs.map((t) => {
    const label = t.type === "terminal"
      ? hosts.find((h) => h.id === t.id)?.name || "SSH"
      : containers.find((c) => c.id === t.id)?.name || "Log";
    return I18n.html`<div class="dock-tab ${t.key === active.key ? "active" : ""}">${button(I18n.html`${icon(t.type === "terminal" ? "terminal" : "box")}<span>${esc(label)}</span>`, `dock-select:${t.key}`, "ghost dock-tab-btn", "", false)}${ib("close", "关闭", `dock-tab-close:${t.key}`, 'class="ghost icon-btn dock-tab-x"')}</div>`;
  }).join("");
  const popoutAction = active.type === "terminal" ? `host-connect:${active.id}` : `logs:${active.id}`;
  const headMarkup = I18n.html`<div class="dock-head"><div class="dock-tabs">${tabsMarkup}</div><div class="actions">${button(state.dock.expanded ? "收起" : "展开", "dock-expand", "ghost")}${button(active.type === "terminal" ? "弹出窗口" : "弹出日志", popoutAction, "ghost")}${ib("close", "关闭", "dock-close")}</div></div>`;
  if (active.type === "terminal") {
    const host = hosts.find((item) => item.id === active.id);
    if (!host) return;
    pane.innerHTML = headMarkup + I18n.html`<div class="dock-body">${terminalMarkup(host)}</div>`;
    return;
  }
  const c = containers.find((item) => item.id === active.id);
  if (!c) return;
  pane.innerHTML = headMarkup + I18n.html`<div class="dock-body dock-log-body"><pre class="log" id="dock-container-log" translate="no" tabindex="0">${esc(Array.from({ length: 35 }, (_, i) => `2026-10-24 14:${String(i).padStart(2, "0")}:00 INFO [demo] ${i % 4 ? "GET /health 200 OK" : "服务已就绪，监听 0.0.0.0:3000"}`).join("\n"))}</pre></div>`;
  const log = $("#dock-container-log");
  if (log) log.scrollTop = log.scrollHeight;
}
function openCommandPalette() {
  if (!state.docker) return;
  const items = [
    ...navItems.filter((n) => state.stage !== "p0" || n[0] !== "containers").map(([id, label, sym]) => ({ label: I18n.t(label), meta: I18n.t("页面"), icon: sym, hash: `#/${id}` })),
    ...hosts.map((h) => ({ label: h.name, meta: `${h.address} · ${h.group}`, icon: "server", hash: `#/hosts/${h.id}` })),
    ...projects.map((p) => ({ label: p.name, meta: p.path, icon: "folder", hash: `#/projects/${p.id}/build` })),
  ];
  const renderList = (q = "") => {
    const term = q.trim().toLowerCase();
    const matched = items.filter((item) => !term || item.label.toLowerCase().includes(term) || item.meta.toLowerCase().includes(term));
    return matched.length
      ? matched.map((item, idx) => I18n.html`<button type="button" class="palette-item ${idx === 0 ? "selected" : ""}" data-action="palette-go:${esc(item.hash)}">${icon(item.icon)}<span>${esc(item.label)}</span><small class="muted mono">${esc(item.meta)}</small></button>`).join("")
      : I18n.html`<div class="pad muted">${I18n.t("没有匹配项")}</div>`;
  };
  modal("快速跳转", I18n.html`<div class="stack"><input name="palette-query" aria-label="${esc(I18n.t("搜索页面、主机或项目…"))}" placeholder="${esc(I18n.t("搜索页面、主机或项目…"))}" autocomplete="off"><div id="palette-list" class="palette-list">${renderList()}</div></div>`);
  const qInput = $('[name="palette-query"]');
  qInput.focus();
  qInput.addEventListener("input", () => { $("#palette-list").innerHTML = renderList(qInput.value); });
  qInput.addEventListener("keydown", (e) => {
    const list = $$(".palette-item", $("#palette-list"));
    if (!list.length) return;
    const cur = Math.max(0, list.findIndex((el) => el.classList.contains("selected")));
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      list[cur]?.classList.remove("selected");
      const next = (cur + (e.key === "ArrowDown" ? 1 : -1) + list.length) % list.length;
      list[next].classList.add("selected");
      list[next].scrollIntoView({ block: "nearest" });
    } else if (e.key === "Enter") {
      e.preventDefault();
      list[cur]?.click();
    }
  });
}
function submitTerminalCommand() {
  const input = $('[name="terminal-command"]');
  const command = input.value.trim();
  if (!command) return;
  const output = $("#ssh-terminal-output");
  output.textContent += `${$("#ssh-terminal-form").dataset.prompt}${command}\n${I18n.t("演示终端不会执行远程命令。")}\n`;
  input.value = "";
  input.parentElement.classList.remove("has-value");
  input.scrollIntoView({ block: "nearest" });
}
function updateHostForm() {
  const form = $("#host-form");
  if (!form) return;
  $$('[name="jump-host"]', form).forEach((control, i) => control.setAttribute("aria-label", I18n.t(I18n.msg`跳板主机 ${i + 1}`)));
  const auth = $('[name="auth"]:checked', form).value;
  const authInput = $("#auth-input");
  if (authInput.dataset.auth !== auth) {
    authInput.dataset.auth = auth;
    authInput.innerHTML = auth === "none" ? "" : field(auth === "key" ? "凭据" : "密码", auth === "key" ? I18n.html`<textarea name="credential" class="mono" placeholder="仅用于演示，请勿粘贴真实私钥"></textarea><small>桌面端可选择私钥文件并填写口令。</small>` : I18n.html`<span class="host-password">${input("credential", "", 'type="password" autocomplete="off" placeholder="留空则每次连接都询问"')}${ib("eye", "显示或隐藏密码", "host-password-toggle")}</span>`);
  }
  for (const [mode, id] of [["jump", "jump-settings"], ["proxy", "proxy-settings"]]) {
    const panel = $(`#${id}`);
    panel.hidden = $('[name="connection-mode"]:checked', form).value !== mode;
    $$('input,select,textarea', panel).forEach((control) => {
      control.disabled = panel.hidden;
      if (panel.hidden) clearHostFieldError(control);
    });
  }
}
function testHost(id) {
  const h = hosts.find((h) => h.id === id);
  if (!h) return;
  if (h.trustedAddress !== h.address || h.trustedPort !== h.port || (h.trustedRoute || '["direct"]') !== savedHostRoute(h)) {
    const changed = !!h.trustedAddress;
    modal(
      changed ? "主机指纹变化：连接已阻断" : "首次连接：确认主机指纹",
      I18n.html`<div class="stack"><div class="notice warning">请通过独立渠道核对主机指纹，不要自动接受。以下指纹仅用于演示。</div>${changed ? I18n.html`<p>旧地址：<code>${esc(h.trustedAddress)}</code></p><p class="mono">旧指纹 SHA256:DEMO_OLD</p>` : ""}<p>地址：<code>${esc(h.address)}</code></p><p class="mono">新指纹 SHA256:DEMO_${h.id}</p></div>`,
      button("取消", "close") +
        button(
          changed ? "更新可信指纹" : "确认演示指纹",
          `host-trust:${id}`,
          "primary",
        ),
    );
    return;
  }
  h.online = true;
  h.refreshedAt = new Date().toLocaleString();
  render();
  toast("连接成功，Docker 已就绪（演示）。");
}
function projectForm() {
  modal(
    "新建项目",
    I18n.html`<form id="project-form" class="stack">${field("项目名", input("name", "", "required"))}</form>`,
    button("取消", "close") + button("创建项目", "project-save", "primary"),
  );
}
function historyDetail(id) {
  const r = history.find((r) => r.id === id);
  if (!r) return;
  const resumeAvailable = state.deploy?.recordId === id && state.deploy.paused &&
    !state.deploy.stopping && r.rows.some((host) => host.status === "等待");
  const healthy = r.rows.filter((h) => h.status === "成功").length;
  modal(
    "发布详情",
    I18n.html`<div class="history-detail">${demoNote()}<div class="history-summary"><strong>${esc(r.project)}</strong><span class="mono muted">${esc(r.tag)}</span><div class="row wrap">${badge(r.result, r.tone)}<span>${healthy}/${r.rows.length} 台通过健康检查</span></div><small>发布于 ${esc(r.time)} · 耗时 ${esc(r.duration)}</small>${r.result !== "成功" && r.message ? I18n.html`<p>${esc(I18n.t(r.message))}</p>` : ""}</div>${releaseScopeNotice(r.scope)}<details class="history-targets" ${r.rows.length <= 4 ? "open" : ""}><summary>目标主机（${r.rows.length} 台）</summary><div class="history-host-list ${r.rows.length > 4 ? "scroll-limited" : ""}">${r.rows
      .map(
        (h) => {
          const outcome = h.status === "已跳过" && h.reason
            ? `失败后跳过：${h.reason}`
            : h.reason || ({
            "成功": "健康检查通过",
            "已启动，未验证就绪": "容器已启动，尚未确认服务就绪",
            "待核实": "远端结果不明，需要重新连接核实",
            "已跳过": "已跳过此主机",
            "已终止": "发布终止，未部署",
            "等待": "尚未开始部署",
          }[h.status] || h.phase);
          const removed = !hosts.some((host) => host.id === h.id);
          const cleanup = h.cleanup === "unknown"
            ? I18n.html`<p>清理结果待核对</p><div class="actions">${button("核对清理结果", `history-cleanup-verify:${r.id}:${h.id}`, "secondary", removed ? "disabled" : "")}${h.cleanupVerified && !removed ? button("继续清理版本材料", `history-cleanup-resume:${r.id}:${h.id}`, "secondary") : ""}</div>${h.cleanupVerified ? I18n.html`<p>仍有版本材料，清理结果待核对。</p>` : ""}`
            : h.cleanup ? I18n.html`<p>版本材料已清理</p>` : "";
          return I18n.html`<div class="history-host"><div class="row between"><strong>${esc(h.name)}</strong>${badge(h.status, h.tone)}</div>${removed ? I18n.html`<p>原主机已删除。</p>` : ""}${h.status !== "成功" ? I18n.html`<p>${esc(I18n.t(outcome))}</p>` : ""}${cleanup}<details><summary>技术信息</summary><div class="history-tech"><div>镜像 <code>${esc(h.image)}</code></div><div>平台 <code>linux/${esc(h.arch)}</code></div>${
            h.timings
              ? I18n.html`<div>${Object.entries(h.timings)
                  .map(([k, v]) => `${esc(I18n.t(k))} ${v}s`)
                  .join(" · ")}</div>`
              : ""
          }</div></details></div>`;
        },
      )
      .join("")}</div></details><section class="history-log"><div class="row between"><h3>构建日志</h3>${r.logs?.length ? button("复制日志", `history-copy-log:${r.id}`, "ghost") : ""}</div><pre class="log" translate="no">${esc(r.logs?.join("\n") || "这条历史记录未保存构建日志。")}</pre></section></div>`,
    resumeAvailable ? button("继续批次", `history-resume-batch:${id}`) : "",
    true,
    true,
  );
}
function rollbackCandidates(record) {
  return record.rows.map((h) => {
    const completed = history
      .flatMap((r) =>
        r.projectId === record.projectId
          ? r.rows
              .filter((row) => row.id === h.id && row.materials && !row.cleanup)
              .map((row) => ({ record: r, row }))
          : [],
      )
      .slice(0, state.keep);
    const current = completed[0],
      previous = completed[1];
    const host = hosts.find((x) => x.id === h.id);
    const reason = !projects.some((p) => p.id === record.projectId)
      ? "项目已删除，无法回滚"
      : deployLocked() && state.deploy.ids.includes(h.id)
        ? "该主机发布中或待核实，不能回滚"
        : !host
          ? "主机已删除"
          : !host.online
            ? "主机离线，无法核实"
            : state.keep === 1
              ? "仅保留当前版本"
              : !previous
                ? "无上一已完成版本"
                : !h.materials
                  ? "本次未更新此主机"
                  : current?.record.id !== record.id
                    ? "所选记录不是当前版本"
                    : "";
    return { id: h.id, name: h.name, current, previous, reason };
  });
}
function rollbackDialog(id) {
  const r = history.find((r) => r.id === id);
  if (!r) return;
  const candidates = rollbackCandidates(r);
  modal(
    "回滚已更新主机",
    I18n.html`<div class="stack"><p class="muted">逐台恢复镜像、Compose 与环境配置，再检查健康状态。每台主机独立选择上一已完成版本。</p>${table(
      ["选择", "主机", "当前版本 → 上一版本", "可回滚状态"],
      candidates.map((c) =>
        row([
          I18n.html`<input type="checkbox" name="rollback-host" value="${c.id}" ${c.reason ? "disabled" : "checked"} aria-label="回滚 ${esc(c.name)}">`,
          esc(c.name),
          I18n.html`<span class="mono">${esc(c.current?.record.tag || "—")}<br>→ ${esc(c.previous?.record.tag || "—")}</span>`,
          badge(
            c.reason || "材料完整（演示）",
            c.reason ? "warning" : "success",
          ),
        ]),
      ),
    )}<div class="notice warning">${I18n.t("HEALTHCHECK 用于判断服务是否真正就绪；历史版本若无此项，恢复后仍标记“已启动，未验证就绪”。原型不会执行真实回滚。")}</div></div>`,
    button("取消", "close") +
      button(
        "确认回滚",
        `rollback-confirm:${id}`,
        "primary",
        candidates.every((c) => c.reason) ? "disabled" : "",
      ),
    true,
  );
}
function showLogs(id) {
  const c = containers.find((c) => c.id === id);
  if (!c) return;
  state.follow = true;
  modal(
    esc(c.name),
    I18n.html`<dl class="log-context">
      <div><dt>主机</dt><dd>${esc(hosts.find((h) => h.id === c.host)?.name || "—")}</dd></div>
      <div><dt>镜像</dt><dd class="mono">${esc(c.image)}</dd></div>
    </dl>
    <div class="row wrap between container-log-toolbar">
      <label class="row"><input type="checkbox" name="follow" checked>跟随</label>
      <div class="actions">${button("停靠到底部", `dock-log:${id}`, "ghost")}${button("停止", `container-stop:${id}`)}${button("重启", `container-restart:${id}`)}</div>
    </div>
    <pre class="log" id="container-log" translate="no" tabindex="0">${esc(Array.from({ length: 35 }, (_, i) => `2026-10-24 14:${String(i).padStart(2, "0")}:00 INFO [demo] ${i % 4 ? "GET /health 200 OK" : "服务已就绪，监听 0.0.0.0:3000"}`).join("\n"))}</pre>
    <div class="row between container-log-footer"><small>仅显示最近 1000 行 (docker logs) · 演示日志</small>${button("回到底部", "log-bottom", "ghost")}</div>`,
    "",
    true,
    true,
    false,
  );
  const log = $("#container-log");
  log.scrollTop = log.scrollHeight;
  log.addEventListener("scroll", () => {
    if (log.scrollTop + log.clientHeight < log.scrollHeight - 12) {
      state.follow = false;
      $('[name="follow"]').checked = false;
    }
  });
  clearInterval(logTimer);
  logTimer = setInterval(() => {
    if (!$("#sheet").open || !$("#container-log"))
      return clearInterval(logTimer);
    if (c.state !== "running") return;
    const lines = log.textContent.split("\n");
    lines.push(
      `${new Date().toLocaleTimeString(I18n.locale)} INFO [demo] GET /health 200 OK`,
    );
    log.textContent = lines.slice(-1000).join("\n");
    if (state.follow) log.scrollTop = log.scrollHeight;
  }, 1500);
}
function releaseImage(project, tag, arch) {
  const prefix = state.registry ? state.registryAddress + "/" : "";
  return prefix + project.image + ":" + tag + "-" + arch;
}
function releaseIssue(p, ids, tag) {
  if (!ids.length) return "请至少选择一台目标主机。";
  if (!projectReady(p) || !state.docker)
    return "请完善项目配置、选择目标主机并启用本地 Docker。";
  const composeError = composeIssue(p);
  if (composeError) return composeError;
  const targets = ids.map((id) => hosts.find((h) => h.id === id));
  if (targets.some((h) => !h?.online))
    return targets.every((h) => !h?.online)
      ? "当前没有在线的目标主机。请检查主机连接后返回发布。"
      : "有目标主机离线，请先测试连接或取消选择。";
  if (p.platform !== "auto" && targets.some((h) => "linux/" + h.arch !== p.platform))
    return "目标平台与所选主机架构不匹配，未开始构建或传输。";
  if (!/^[\w][\w.-]{0,110}$/.test(tag))
    return "发布标识只能包含字母、数字、下划线、点和连字符，长度不超过 111。";
  if (state.stage === "p0" && new Set(targets.map((host) => host.arch)).size > 1)
    return "混合架构发布仍在验收。请通过「调整目标」选择相同架构的主机。";
  return "";
}
function startDeploy() {
  if (deployLocked()) return;
  const p = projects.find((p) => p.id === state.selectedProject) || projects[0];
  const ids = selectedDeployHosts(p);
  const tag = $("#release-tag")?.textContent.trim() || releaseTag(p);
  const issue = releaseIssue(p, ids, tag);
  if (issue) return toast(issue, true);
  const reuse = ids.every((id) => demoReleaseImages.has(releaseImage(p, tag, hosts.find((h) => h.id === id).arch)));
  const undoButton = $('[data-action="toast-undo"]');
  if (undoButton) removeToast(undoButton.closest(".toast"));
  state.undoSkip = null;
  const d = (state.deploy = {
    ids,
    tag,
    project: p.name,
    projectId: p.id,
    scope: releaseScope(p, ids),
    registry: state.registry,
    parallel: state.parallel,
    scenario: state.scenario,
    push: 0,
    running: true,
    paused: false,
    reuse,
    build: reuse ? "完成" : "构建中",
    result: "",
    tone: "info",
    message: reuse ? "复用本机镜像，准备分发。" : "在开发机校验并构建镜像…",
    logs: [
      `[演示] 传输方式：${state.registry ? "Registry push / pull" : "SSH save / SFTP / load"}`,
      `[演示] 目标平台：${[...new Set(ids.map((id) => `linux/${hosts.find((h) => h.id === id).arch}`))].join("、")}`,
      "[演示] 校验 Compose 路径、镜像变量与目标平台",
      "[演示] 校验远端禁用 build、主机架构及本地构建能力",
      reuse ? "[演示] 复用本机镜像，跳过构建" : "[演示] 本地 Docker build 启动",
    ],
    rows: ids.map((id) => {
      const h = hosts.find((h) => h.id === id);
      return {
        id,
        name: h.name,
        arch: h.arch,
        image: releaseImage(p, tag, h.arch),
        status: "等待",
        tone: "muted",
        phase: "—",
        percent: 0,
        elapsed: "—",
        timings: {},
      };
    }),
    tick: reuse ? 1 : 0,
    failed: false,
    stopping: false,
  });
  render();
  focusReleaseTitle("#release-run-title");
  d.timer = setInterval(() => deployTick(d), 900);
}
function focusReleaseTitle(selector) {
  window.scrollTo(0, 0);
  $("#content").scrollTop = 0;
  $(selector)?.focus({ preventScroll: true });
}
function deployTick(d) {
  if (state.deploy !== d || !d.running) return clearInterval(d.timer);
  d.tick++;
  if (d.tick === 1 && !d.reuse) {
    d.logs.push("[演示] Docker #1 [internal] load build definition · completed",
      "[演示] Docker #2 RUN · running",
      "[演示] Docker #2 · vite building for production...",
      "[演示] Docker #2 · transforming modules...");
  }
  if (d.tick === 2) {
    d.build = "完成";
    d.rows.forEach((row) => demoReleaseImages.add(row.image));
    if (!d.reuse) {
      d.logs.push("[演示] Docker #2 · 128 modules transformed.",
        "[演示] Docker #2 · dist/index.html  1.24 kB",
        "[演示] Docker #2 · built in 1.02s",
        "[演示] Docker #2 RUN · completed",
        "[演示] Docker #3 exporting to image · completed");
      d.logs.push("[演示] 本地构建完成；校验有效 HEALTHCHECK 与最终镜像 tag");
      d.message = "构建后预检通过，准备分发镜像。";
    }
    if (d.scenario === "unverified" && d.ids.length > 1) {
      d.running = false;
      d.result = "构建后预检失败";
      d.tone = "destructive";
      d.message =
        "多主机发布必须提供有效 HEALTHCHECK，所有主机保持等待，未开始传输。";
      d.logs.push("[演示] " + d.message);
      clearInterval(d.timer);
      saveDeployRecord(d);
      updateReleaseRun(d);
      toast(d.message, true);
      return;
    }
  }
  if (d.tick < 3) {
    updateReleaseRun(d);
    return;
  }
  if (d.registry && d.push < 100 && !d.stopping) {
    d.push = Math.min(100, d.push + 34);
    d.message = I18n.msg`按架构推送到 Registry：${d.push}%`;
    d.logs.push(I18n.msg`[演示] 本地各架构 push ${d.push}%`);
    updateReleaseRun(d);
    return;
  }
  const active = d.rows.filter((r) =>
    ["传输中", "部署中", "健康检查中"].includes(r.status),
  );
  if (!active.length && !d.paused && !d.stopping) {
    const pending = d.rows
      .filter((r) => r.status === "等待")
      .slice(0, d.parallel);
    pending.forEach((r) => {
      r.status = "传输中";
      r.tone = "info";
      r.phase = d.registry ? "拉取镜像" : "SFTP 传输";
      r.percent = 0;
      d.logs.push(`[演示] ${r.name}：${d.registry ? "开始拉取镜像" : "开始传输镜像"}`);
    });
  }
  d.rows.forEach((r, i) => {
    if (["传输中", "部署中", "健康检查中"].includes(r.status))
      r.timings[r.status] = (r.timings[r.status] || 0) + 1;
    if (r.status === "传输中") {
      r.percent += 25;
      r.elapsed = d.tick - 2 + "s";
      const loadInterrupted = d.scenario === "load-unknown" && r.percent >= 100;
      if (!d.failed && !d.registry && i === 0 && (d.scenario === "upload-unknown" || loadInterrupted)) {
        r.status = "待核实";
        r.tone = "warning";
        r.phase = loadInterrupted ? "镜像加载中断" : "上传中断";
        r.reason = loadInterrupted ? "远端镜像加载中断，结果待核实。" : "SSH 上传中断，远端结果待核实。";
        d.failed = true;
        d.paused = true;
        d.message = "结果待核实；核实前不可重试或跳过。";
        d.logs.push(`[演示] ${r.name}：${r.reason}`);
        return;
      }
      if (r.percent >= 100) {
        r.status = "部署中";
        r.phase = "docker compose up -d";
        d.logs.push(
          I18n.msg`[演示] ${hosts.find((h) => h.id === d.ids[i])?.name} 镜像传输完成`,
        );
      }
    } else if (r.status === "部署中") {
      const needsVerification = ["unknown", "unknown-healthy"].includes(d.scenario);
      if (!d.failed && i === 0 && (d.scenario === "failure" || needsVerification)) {
        r.status = needsVerification ? "待核实" : "失败";
        r.tone = needsVerification ? "warning" : "destructive";
        r.phase =
          needsVerification ? "SSH 断开，远端结果未知" : "容器启动失败";
        r.reason = needsVerification
          ? "SSH 连接中断，无法确认远端 Compose 是否已启动。"
          : "端口 8080 已被占用，docker compose up -d 未完成。";
        d.logs.push(`[演示] ${r.name}：${r.reason}`);
        d.failed = true;
        d.paused = true;
        d.message =
          needsVerification
            ? "结果待核实；核实前不可重试或跳过。"
            : "发布暂停；已启动任务继续至可确认状态。";
      } else {
        r.status = "健康检查中";
        r.tone = "warning";
        r.phase = "等待 Docker HEALTHCHECK";
        d.logs.push(`[演示] ${r.name}：Compose 已启动，等待健康检查`);
      }
    } else if (r.status === "健康检查中") {
      r.status = d.scenario === "unverified" ? "已启动，未验证就绪" : "成功";
      r.tone = d.scenario === "unverified" ? "warning" : "success";
      r.phase = d.scenario === "unverified" ? "容器 running" : "健康检查通过";
      r.elapsed = d.tick - 2 + "s";
      r.materials = true;
      r.reason = "";
      d.logs.push(`[演示] ${r.name}：${d.scenario === "unverified" ? "容器运行中，但没有有效的健康检查" : "健康检查通过，服务已就绪"}`);
    }
  });
  const hasActive = d.rows.some((r) =>
    ["传输中", "部署中", "健康检查中"].includes(r.status),
  );
  if (d.stopping && !hasActive) {
    d.rows
      .filter((r) => r.status === "等待")
      .forEach((r) => {
        r.status = "已终止";
        r.phase = "未执行";
        d.logs.push(`[演示] ${r.name}：发布已终止，此主机未开始`);
      });
    finishDeploy(d);
  } else if (
    !hasActive &&
    !d.rows.some((r) => ["等待", "失败", "待核实"].includes(r.status))
  )
    finishDeploy(d);
  else if (d.paused && !hasActive) {
    d.running = false;
    clearInterval(d.timer);
    saveDeployRecord(d);
  }
  updateReleaseRun(d);
}
function updateReleaseRun(d) {
  const run = $(".release-targets");
  if (run) {
    const locked = deployLocked();
    const status = $("#release-status", run);
    const message = $(".release-message", run);
    const stop = $('[data-action="deploy-stop"]', run);
    const next = $("#release-next", run);
    if (stop === document.activeElement && (!locked || d.stopping))
      $("#release-run-title", run).focus({ preventScroll: true });
    stop.hidden = !locked || d.stopping;
    next.hidden = locked;
    if (updateReleaseMarkup(status, releaseStatus(d)) && !d.running && d.tone === "success")
      transitionFrom(status, { scale: 1.06 });
    updateReleaseMarkup(message, esc(I18n.t(String(d.message))));
    message.className = "release-message " + (d.tone || "");
    $$(".table-wrap tbody tr", run).forEach((row, i) => {
      const cells = $$(".release-cell", row);
      const target = d.rows[i];
      releaseRowCells(target).forEach((markup, column) => {
        const cell = cells[column];
        const bar = column === 2 && target.status === "传输中" && $(".progress", cell);
        if (bar) {
          bar.setAttribute("aria-valuenow", target.percent);
          bar.firstElementChild.style.width = `${target.percent}%`;
          $("small", cell).textContent = `${target.percent}%`;
          releaseMarkup.set(cell, markup);
        } else if (updateReleaseMarkup(cell, markup) && column === 0 && target.tone === "success") {
          transitionFrom($(".badge", cell), { scale: 1.06 });
        }
      });
    });
    const impact = $("#release-impact", run);
    const details = $(".deploy-diagnostics", impact);
    const focused = impact.contains(document.activeElement) ? document.activeElement : null;
    if (updateReleaseMarkup(impact, deployImpactSummary(d))) {
      const current = $(".deploy-diagnostics", impact);
      if (current && details) current.replaceWith(details);
      if (focused && !focused.isConnected) {
        const replacement = $$("[data-action]", impact).find((el) => el.dataset.action === focused.dataset.action);
        (replacement || $("#release-run-title", run)).focus({ preventScroll: true });
      } else if (focused) focused.focus({ preventScroll: true });
    }
    const log = $("#build-log", run);
    const follow = log.scrollHeight - log.scrollTop - log.clientHeight < 16;
    const lines = d.logs.join("\n");
    if (log.textContent !== lines) {
      const scroll = log.scrollTop;
      log.textContent = lines;
      log.scrollTop = follow ? log.scrollHeight : scroll;
    }
  } else if (!d.running && state.route === "deploy" && state.tab === "history") {
    render();
  }
  renderShellProgress();
}
const releaseMarkup = new WeakMap();
function updateReleaseMarkup(element, markup) {
  if ((releaseMarkup.get(element) ?? element.innerHTML) === markup) return false;
  element.innerHTML = markup;
  releaseMarkup.set(element, markup);
  return true;
}
function renderShellProgress() {
  // Overview has no live log; redraw it only when the task's visible state changes.
  const task = $("#dashboard-task");
  if (state.route === "dashboard" && task && task.dataset.state !== dashboardTaskKey(state.deploy)) render();
  syncReleaseIndicators();
}
function syncReleaseIndicators() {
  const running = state.deploy?.running && !state.deploy.paused;
  const marker = $(".global-progress");
  if (running) {
    if (!marker) $("#topbar").insertAdjacentHTML("beforeend", I18n.html`<div class="global-progress" role="progressbar" aria-label="发布进行中"></div>`);
    const link = $('#sidebar a[href="#/deploy"]');
    if (link && !$(".dot", link)) link.insertAdjacentHTML("beforeend", '<span class="dot info"></span>');
  } else {
    marker?.remove();
    $("#sidebar nav .dot")?.remove();
  }
  const onlineCount = hosts.filter((host) => host.online).length;
  const dockCount = state.dock?.tabs?.length || 0;
  const statusbar = $("#statusbar");
  const status = JSON.stringify([I18n.locale, onlineCount, hosts.length, running && state.deploy.project, dockCount]);
  if (statusbar.dataset.status === status) return;
  statusbar.dataset.status = status;
  statusbar.innerHTML = I18n.html`<div class="row"><span>${esc(I18n.t("在线主机"))} ${onlineCount}/${hosts.length}</span>${running ? I18n.html`<span class="statusbar-sep release-indicator"></span><a href="#/deploy" class="info release-indicator">${esc(state.deploy.project)} · ${I18n.t("进行中")}</a>` : ""}${dockCount ? I18n.html`<span class="statusbar-sep"></span>${button(I18n.html`${icon("terminal")}<span>${I18n.t("底部工作区")} (${dockCount})</span>`, "dock-toggle", "ghost statusbar-btn", "", false)}` : ""}</div><span class="muted">v0.1</span>`;
}
function finishDeploy(d) {
  // A verified host must not end another host's in-flight deployment.
  if (d.rows.some((r) => ["传输中", "部署中", "健康检查中"].includes(r.status)))
    return;
  clearInterval(d.timer);
  d.running = false;
  d.paused = false;
  if (d.stopping)
    d.rows
      .filter((r) => r.status === "等待")
      .forEach((r) => {
        r.status = "已终止";
        r.phase = "未执行";
        d.logs.push(`[演示] ${r.name}：发布已终止，此主机未开始`);
      });
  const unknown = d.rows.some((r) => r.status === "待核实");
  const good = d.rows.filter((r) => r.status === "成功").length;
  d.result = unknown
    ? "结果待核实"
    : d.stopping
      ? "已终止"
      : good === d.rows.length
        ? "成功"
        : d.rows.some((r) => r.status === "已启动，未验证就绪")
          ? "已启动，未验证就绪"
          : "部分完成";
  d.tone =
    unknown || d.result.includes("未验证")
      ? "warning"
      : good === d.rows.length
        ? "success"
        : "destructive";
  d.message = I18n.msg`${d.result} · ${good}/${d.rows.length} 健康成功 · 耗时 ${d.tick}s`;
  d.logs.push("[演示] " + d.message);
  saveDeployRecord(d);
  toast("演示发布：" + d.result, {
    tone: d.tone === "success" ? "success" : d.tone === "warning" ? "warning" : "error",
  });
}
function saveDeployRecord(d) {
  const record = {
    id: d.recordId || Math.max(Date.now(), ...history.map((item) => item.id + 1)),
    time: historyTime(),
    project: d.project,
    projectId: d.projectId,
    tag: d.tag,
    result: d.result || (d.paused ? "已暂停" : "进行中"),
    tone: d.tone,
    duration: d.tick + "s",
    message: d.message,
    logs: [...d.logs],
    targets: [...d.ids],
    scope: d.scope,
    rows: structuredClone(d.rows),
  };
  const index = history.findIndex((r) => r.id === d.recordId);
  if (index < 0) history.unshift(record);
  else history[index] = record;
  d.recordId = record.id;
}
function resumeDeploy(index, skip = false) {
  const d = state.deploy;
  if (!d || d.stopping || d.rows[index]?.status !== "失败") return;
  const snapshot = skip ? structuredClone(d.rows[index]) : null;
  const name = esc(d.rows[index].name);
  Object.assign(
    d.rows[index],
    skip
      ? { status: "已跳过", tone: "muted", phase: "用户跳过" }
      : { status: "传输中", tone: "info", phase: "重试传输", percent: 0 },
  );
  d.logs.push(`[演示] ${d.rows[index].name}：${skip ? "失败后跳过此主机" : "用户重试镜像传输"}`);
  d.paused = d.rows.some((r) => ["失败", "待核实"].includes(r.status));
  d.running = true;
  d.message = "继续发布，不重新构建镜像。";
  clearInterval(d.timer);
  d.timer = setInterval(() => deployTick(d), 900);
  render();
  if (skip) {
    const undo = { deploy: d, index, snapshot };
    state.undoSkip = undo;
    const notification = toast(I18n.msg`已跳过 ${d.rows[index].name}（演示）。8 秒内可撤销。`, {
      tone: "info",
      action: { label: "撤销", action: "toast-undo" },
    });
    if (lastInputWasKeyboard) $(".toast-action", notification)?.focus();
    setTimeout(() => {
      if (state.undoSkip === undo) state.undoSkip = null;
    }, TOAST_DURATION.info);
  } else {
    state.undoSkip = null;
    toast(I18n.t(I18n.msg`已重试 ${name}（演示）；仅该主机重新传输。`), {
      tone: "info",
    });
  }
}
function updateProjectReadiness(p) {
  p.ready = !!(
    !p.restoreNeedsReview &&
    p.service &&
    !composeIssue(p) &&
    p.hostIds.length
  );
}
function projectReadyLabel(p) {
  return p.demo && !p.directoryHandle ? "可演示发布" : "就绪";
}
function projectReadiness(p) {
  if (!projectReady(p)) return badge("待完善", "warning");
  return badge(projectReadyLabel(p), "success");
}
function projectReady(p) {
  if (!p.ready || (p.nameDraft !== undefined && p.nameDraft !== p.name)) return false;
  const m = manifestFor(p);
  if (p.demo && !p.directoryHandle && !state.previewYamlProject) return JSON.stringify(m) === JSON.stringify(p.manifest) && JSON.stringify(targetDraftFor(p)) === JSON.stringify(targetRowsFor(p)) && p.name === p.demoName;
  return !!p.directoryHandle && p.manifestSource !== null && p.manifestName === p.name && m.builds.length === 1 && !state.previewYamlError && JSON.stringify(m) === JSON.stringify(p.manifest) &&
    JSON.stringify(targetDraftFor(p)) === JSON.stringify(targetRowsFor(p));
}
function selectedDeployHosts(p) {
  return p.hostIds.filter((id) => state.selectedHosts.includes(id) && hosts.some((h) => h.id === id));
}
function releaseScope(project, targets) {
  const omitted = project.hostIds.filter((id) => !targets.includes(id)).map((id) => {
    const host = hosts.find((item) => item.id === id);
    let reason = "本次未选";
    if (!host) reason = "主机已不存在";
    else if (!host.online) reason = "离线";
    return { name: host?.name || String(id), reason };
  });
  return { selected: targets.length, total: project.hostIds.length, omitted };
}
function releaseScopeNotice(scope) {
  if (!scope?.omitted.length) return "";
  return I18n.html`<aside class="notice warning release-scope">
    <strong>${esc(I18n.t(I18n.msg`本次发布范围 ${scope.selected}/${scope.total} 台`))}</strong>
    <ul>${scope.omitted.map(({ name, reason }) => I18n.html`<li>${esc(I18n.t(I18n.msg`${name} · ${I18n.t(reason)} · 未发布`))}</li>`).join("")}</ul>
  </aside>`;
}
function targetChips(ids, selection) {
  return I18n.html`<ol class="target-chips">${ids.map((id, index) => {
    const h = hosts.find((h) => h.id === id);
    if (!h) return "";
    const checked = selection?.includes(id);
    const name = selection
      ? I18n.html`<label><input type="checkbox" name="deploy-target" value="${id}"
          ${checked ? "checked" : ""}><strong>${esc(h.name)}</strong></label>`
      : I18n.html`<strong class="target-name"><span class="target-order">${index + 1}.</span> ${esc(h.name)}</strong>`;
    return I18n.html`<li class="target-chip">
      ${name}<span class="mono">${esc(h.address)}</span><small>${esc(h.arch)}</small>
      ${badge(h.online ? "在线" : "离线", h.online ? "success" : "destructive")}
    </li>`;
  }).join("")}</ol>`;
}
function deployImpactSummary(d) {
  const failed = d.rows.filter((r) => r.status === "失败");
  const pending = d.rows.filter((r) => r.status === "待核实");
  const done = d.rows.filter((r) => r.status === "成功");
  if (!failed.length && !pending.length) return "";
  const pendingOnly = !failed.length;
  const tone = pendingOnly ? "warning" : "destructive";
  const title = pendingOnly
    ? I18n.t(I18n.msg`${pending.length} 台待核实 · ${done.length} 台已成功`)
    : failed.length && pending.length
      ? I18n.t(I18n.msg`${failed.length} 台失败 · ${pending.length} 台待核实 · ${done.length} 台已成功`)
      : I18n.t(I18n.msg`${failed.length} 台失败 · ${done.length} 台已成功`);
  return I18n.html`<section class="notice ${tone} deploy-impact" aria-label="发布异常">
    <div class="deploy-impact-head">${icon("alert")}<strong>${title}</strong></div>
    <ul class="deploy-issues">${[...failed, ...pending].map((r) =>
      I18n.html`<li><p><strong>${esc(r.name)}</strong> · ${esc(I18n.t(r.reason || "原因未记录"))}</p>
      ${deployRowActions(r, d.rows.indexOf(r), d)}</li>`
    ).join("")}</ul>
    <details class="deploy-diagnostics">
      <summary>诊断与日志</summary>
      <p class="muted">发布状态仅保存在当前会话，刷新页面会清除进行中的任务与诊断。</p>
      <div class="actions">${button("复制诊断", "deploy-copy-diagnosis", "ghost")}${button("查看日志", "deploy-focus-log", "ghost")}</div>
    </details>
  </section>`;
}
document.addEventListener("submit", (e) => {
  e.preventDefault();
  if (e.target.id === "ssh-terminal-form") submitTerminalCommand();
  if (e.target.id === "group-create-form") $('[data-action="group-create"]', e.target).click();
});
document.addEventListener("input", (e) => {
  const name = e.target.name || "";
  if (name === "terminal-command") {
    e.target.parentElement.classList.toggle("has-value", !!e.target.value);
    return;
  }
  if (!name.startsWith("manifest-")) return;
  const p = project();
  if (!p) return;
  const m = manifestFor(p);
  const parts = name.split("-");
  if (name === "manifest-name") p.nameDraft = e.target.value;
  else if (name === "manifest-tag") m.tag = e.target.value;
  else if (parts[1] === "file") m.files[Number(parts[2])] = e.target.value;
  else if (parts[1] === "group" || parts[1] === "host") targetDraftFor(p)[Number(parts[2])][parts[1]] = e.target.value;
  else if (["service", "dockerfile", "image", "platform"].includes(parts[1])) m.builds[Number(parts[2])][parts[1]] = e.target.value;
  else if (parts[1] === "arg") m.builds[Number(parts[3])].args[Number(parts[4])][parts[2] === "key" ? 0 : 1] = e.target.value;
  p.manifestErrors = (p.manifestErrors || []).filter((issue) => issue.field !== name);
  paintManifestErrors(p);
  syncProjectDraft();
});
document.addEventListener("change", (e) => {
  if (e.target.name?.startsWith("manifest-")) e.target.dispatchEvent(new Event("input", { bubbles: true }));
});
document.addEventListener("click", (e) => {
  const link = e.target.closest("#sidebar nav a");
  if (!link || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  if (ScreenLock.isLocked) return;
  if (location.hash !== link.hash) location.hash = link.hash;
  parseRoute();
});
document.addEventListener("click", async (e) => {
  const el = e.target.closest("[data-action]");
  if (!el || el.disabled) return;
  if (ScreenLock.isLocked) return;
  const [action, ...parts] = el.dataset.action.split(":");
  if (el.getAttribute("role") === "tab") pendingTabFocus = el.dataset.action;
  if (action.startsWith("screen-")) return ScreenLock.handleAction(action);
  if (!state.docker && !["preview", "preview-apply", "theme", "menu", "close", "docker-setup", "docker-detect"].includes(action)) return;
  const arg = parts.join(":");
  const id = Number(arg);
  if (action.startsWith("backup-")) return BackupUI.handleAction(action, arg);
  if (action === "noop") return;
  if (action === "clear-filter") {
    const control = $(`[name="${arg}-filter"]`);
    if (!control) return;
    control.value = "";
    control.dispatchEvent(new Event("input", { bubbles: true }));
    control.focus();
    return;
  }
  if (action === "history-prev" || action === "history-next") {
    state.historyPage = Math.max(
      0,
      state.historyPage + (action === "history-next" ? 1 : -1),
    );
    render();
    return;
  }
  if (action === "close") return close();
  if (action === "menu") return setNavDrawer(!$("#sidebar").classList.contains("open"));
  if (action === "nav") {
    const hash = "#/" + arg;
    if (location.hash === hash) parseRoute();
    else location.hash = hash;
    return;
  }
  if (action === "tab") {
    const hash = `#/${state.route}/${state.id}/${arg}`;
    if (location.hash === hash) pendingTabFocus = "";
    location.hash = hash;
    return;
  }
  if (action === "theme") {
    theme(document.documentElement.classList.contains("dark") ? "light" : "dark");
    return;
  }
  if (action === "docker-setup")
    return modal(
      "安装本机 Docker",
      I18n.html`<div class="stack"><p>选择本机操作系统，按 Docker 官方指引安装并启动 Docker。</p><div class="docker-install-links"><a href="https://docs.docker.com/desktop/setup/install/windows-install/" target="_blank" rel="noopener noreferrer">Windows · Docker Desktop</a><a href="https://docs.docker.com/desktop/setup/install/mac-install/" target="_blank" rel="noopener noreferrer">macOS · Docker Desktop</a><a href="https://docs.docker.com/engine/install/" target="_blank" rel="noopener noreferrer">Linux · Docker Engine</a></div><p class="muted">网页原型不会执行安装或检测；安装完成后可在预览选项中模拟检测结果。</p></div>`,
      button("关闭", "close"),
    );
  if (action === "sidebar-toggle") {
    state.sidebarCollapsed = !state.sidebarCollapsed;
    document.documentElement.classList.toggle("sidebar-collapsed", state.sidebarCollapsed);
    el.setAttribute("aria-pressed", String(state.sidebarCollapsed));
    return;
  }
  if (action === "command-palette") {
    if (el.closest("#sidebar")) setNavDrawer(false);
    return openCommandPalette();
  }
  if (action === "palette-go") {
    close();
    location.hash = parts.join(":");
    return;
  }
  if (action === "dock-terminal") {
    close();
    openDockTab("terminal", Number(arg));
    $('[name="terminal-command"]', $("#dock-pane"))?.focus();
    return;
  }
  if (action === "dock-log") {
    close();
    openDockTab("log", arg);
    return;
  }
  if (action === "dock-select") {
    state.dock.activeKey = parts.join(":");
    renderDock();
    return;
  }
  if (action === "dock-tab-close") {
    const targetKey = parts.join(":");
    state.dock.tabs = state.dock.tabs.filter((t) => t.key !== targetKey);
    if (!state.dock.tabs.length) state.dock.open = false;
    else if (state.dock.activeKey === targetKey) state.dock.activeKey = state.dock.tabs[0].key;
    render();
    return;
  }
  if (action === "dock-expand") {
    state.dock.expanded = !state.dock.expanded;
    renderDock();
    return;
  }
  if (action === "dock-toggle") {
    state.dock.open = !state.dock.open;
    renderDock();
    return;
  }
  if (action === "dock-close") {
    state.dock.open = false;
    renderDock();
    return;
  }
  if (action === "preview")
    return modal(
      "原型预览选项",
      I18n.html`<div class="stack"><p class="muted">仅改变演示状态，不连接任何真实服务。</p>${field(
        "迭代阶段",
        select(
          "preview-stage",
          [
            ["p0", "P0 · 同架构发布"],
            ["p1", "P1 · 多机 / 监控 / 容器"],
            ["p2", "P2 · 趋势 / 告警"],
          ],
          state.stage,
        ),
      )}${field(
        "页面状态",
        select(
          "preview-view",
          [
            ["normal", "正常"],
            ["loading", "加载"],
            ["empty", "空状态"],
            ["error", "错误"],
            ["denied", "无权限"],
          ],
          state.view,
        ),
      )}${field(
        "发布情景",
        select(
          "preview-scenario",
          [
            ["success", "健康成功"],
            ["failure", "部署失败"],
            ["unknown", "SSH 断开 / 待核实"],
            ["unknown-healthy", "SSH 断开 / 核实后健康"],
            ["upload-unknown", "上传中断 / 待核实"],
            ["load-unknown", "镜像加载中断 / 待核实"],
            ["unverified", "单主机无 HEALTHCHECK"],
          ],
          state.scenario,
        ),
      )}<label class="row"><input name="preview-docker" type="checkbox" ${state.docker ? "checked" : ""}>本地 Docker 可用</label><label class="row"><input name="preview-host-docker-missing" type="checkbox" ${state.previewDockerMissing ? "checked" : ""}>web-1 的 Docker 未安装</label><label class="row"><input name="preview-mirrors" type="checkbox" ${state.previewMirrors ? "checked" : ""}>主机镜像源配置</label><label class="row"><input name="preview-yaml-project" type="checkbox" ${state.previewYamlProject ? "checked" : ""}>开发者配置项目</label><label class="row"><input name="preview-yaml-error" type="checkbox" ${state.previewYamlError ? "checked" : ""}>目标主机缺失</label><small>所有表格、进度和日志均为演示数据；刷新页面重置业务数据。</small></div>`,
      button("应用", "preview-apply", "primary"),
    );
  if (action === "preview-apply") {
    if (deployLocked())
      return toast("发布尚未结束，暂不能切换演示情景。", true);
    state.stage = $('[name="preview-stage"]').value;
    state.view = $('[name="preview-view"]').value;
    state.scenario = $('[name="preview-scenario"]').value;
    state.docker = $('[name="preview-docker"]').checked;
    state.previewDockerMissing = $('[name="preview-host-docker-missing"]').checked;
    state.previewMirrors = $('[name="preview-mirrors"]').checked;
    state.previewYamlProject = $('[name="preview-yaml-project"]').checked;
    state.previewYamlError = $('[name="preview-yaml-error"]').checked;
    if (state.stage === "p0" && state.route === "containers") state.route = "dashboard";
    close();
    render();
    return;
  }
  if (action === "retry") {
    state.view = "normal";
    render();
    return;
  }
  if (action === "host-groups") return manageHostGroups();
  if (action === "group-create" || action === "host-group-create") {
    const inHostForm = action === "host-group-create";
    const input = $(`[name="${inHostForm ? "new-host-group" : "group-name"}"]`);
    const name = input.value.trim();
    const issue = groupNameIssue(name);
    if (issue) return toast(issue, true);
    hostGroups.push(name);
    if (inHostForm) {
      const option = document.createElement("option");
      option.value = name;
      option.textContent = name;
      $('[name="group"]', $("#host-form")).append(option);
      $('[name="group"]', $("#host-form")).value = name;
      $("#new-host-group").hidden = true;
      input.value = "";
    } else {
      render();
      manageHostGroups(-1, "");
    }
    return;
  }
  if (action === "host-group-new") {
    const entry = $("#new-host-group");
    entry.hidden = !entry.hidden;
    if (!entry.hidden) $('[name="new-host-group"]', entry).focus();
    return;
  }
  if (action === "group-rename" || action === "group-rename-save" || action === "group-delete") {
    const name = hostGroups[id];
    const draft = $('[name="group-name"]')?.value || "";
    if (!name) return;
    if (groupReference(name)) return toast("该分组已被项目目标引用，请先调整项目目标。", true);
    if (action === "group-rename") return manageHostGroups(id);
    if (action === "group-delete") {
      if (hosts.some((host) => host.group === name)) return toast("请先将组内主机移至其他分组。", true);
      hostGroups.splice(id, 1);
      if (state.group === name) state.group = "all";
    } else {
      const next = $('[name="rename-group"]').value.trim();
      const issue = groupNameIssue(next, name);
      if (issue) return toast(issue, true);
      hostGroups[id] = next;
      hosts.filter((host) => host.group === name).forEach((host) => (host.group = next));
      if (state.group === name) state.group = next;
    }
    render();
    manageHostGroups(-1, draft);
    return;
  }
  if (action === "host-new" || action === "host-edit") return hostForm(id);
  if (action === "host-copy") return hostForm(0, id);
  if (action === "host-connect") return openHostTerminal(id);
  if (action === "host-password-toggle") {
    const input = $("input", el.closest(".host-password"));
    input.type = input.type === "password" ? "text" : "password";
    return;
  }
  if (action === "host-jump-add") {
    const row = $("#jump-hosts .host-jump-row").cloneNode(true);
    $("select", row).value = "";
    $("#jump-hosts").append(row);
    updateHostForm();
    return;
  }
  if (action === "host-jump-remove") {
    const rows = $$("#jump-hosts .host-jump-row");
    if (rows.length > 1) el.closest(".host-jump-row").remove();
    else $("select", rows[0]).value = "";
    updateHostForm();
    return;
  }
  if (action === "host-form-test") {
    const f = $("#host-form"),
      h = hosts.find((h) => h.id === Number(f.dataset.id));
    if (!validateHostForm(f)) return;
    f.dataset.testAddress = $('[name="address"]', f).value.trim();
    f.dataset.testPort = $('[name="port"]', f).value;
    f.dataset.testRoute = hostRoute(f);
    const changed =
      h?.trustedAddress &&
      (h.trustedAddress !== f.dataset.testAddress ||
        h.trustedPort !== Number(f.dataset.testPort));
    $("#test-result").innerHTML =
      I18n.html`<div class="notice warning"><h3>${changed ? I18n.t("主机指纹变化：连接已阻断") : I18n.t("首次连接：核对 SSH 主机指纹")}</h3>${changed ? I18n.t('<p class="mono">旧指纹 SHA256:DEMO_OLD</p>') : ""}<p class="mono">新指纹 SHA256:DEMO_ONLY_NOT_A_REAL_FINGERPRINT</p><p>请通过独立渠道核对指纹。这里只演示确认流程。</p>${button(changed ? I18n.t("更新可信指纹") : I18n.t("确认演示指纹"), "fingerprint-confirm")}</div>`;
    return;
  }
  if (action === "fingerprint-confirm") {
    const f = $("#host-form");
    if (
      f.dataset.testAddress !== $('[name="address"]', f).value.trim() ||
      f.dataset.testPort !== $('[name="port"]', f).value ||
      f.dataset.testRoute !== hostRoute(f)
    ) {
      $("#test-result").innerHTML = I18n.t(
        '<p class="warning">连接目标已变化，请重新测试连接并核对指纹。</p>',
      );
      return;
    }
    f.dataset.trustedAddress = f.dataset.testAddress;
    f.dataset.trustedPort = f.dataset.testPort;
    f.dataset.trustedRoute = f.dataset.testRoute;
    $("#test-result").innerHTML = I18n.t(
      '<p class="success">连接成功，Docker 已就绪（模拟结果）。</p>',
    );
    return;
  }
  if (action === "host-save") {
    const f = $("#host-form");
    if (!validateHostForm(f)) return;
    const data = new FormData(f);
    let h = hosts.find((h) => h.id === Number(f.dataset.id));
    const changes = {
      name: data.get("name").trim() || data.get("address").trim(),
      address: data.get("address").trim(),
      port: Number(data.get("port")),
      user: data.get("user").trim(),
      group: data.get("group").trim() || "未分组",
      auth: data.get("auth"),
      connectionMode: data.get("connection-mode"),
      jumpHostIds: data.getAll("jump-host").map(Number),
      proxyType: data.get("proxy-type") || "http",
      proxyAddress: data.get("proxy-address")?.trim() || "",
      proxyPort: Number(data.get("proxy-port") || 0),
      proxyUser: data.get("proxy-user")?.trim() || "",
      note: data.get("note").trim(),
    };
    if (Number(f.dataset.copyId) && hosts.some((host) => host.address.toLowerCase() === changes.address.toLowerCase() && host.port === changes.port && host.user === changes.user)) {
      return toast("已有相同的 SSH 连接。请修改地址、端口或用户名。", true);
    }
    const trustedAddress = f.dataset.trustedAddress || h?.trustedAddress || "";
    const trustedPort = Number(f.dataset.trustedPort || h?.trustedPort || 0);
    const trustedRoute = f.dataset.trustedRoute || h?.trustedRoute || '["direct"]';
    const route = hostRoute(f);
    if (h)
      Object.assign(h, changes, {
        trustedAddress,
        trustedPort,
        trustedRoute,
        online:
          trustedAddress === changes.address && trustedPort === changes.port && trustedRoute === route,
      });
    else
      hosts.push({
        ...changes,
        id: Date.now(),
        trustedAddress,
        trustedPort,
        trustedRoute,
        online:
          trustedAddress === changes.address && trustedPort === changes.port && trustedRoute === route,
        cpu: 0,
        memory: 0,
        disk: 0,
        containers: 0,
        arch: "amd64",
      });
    close();
    state.view = "normal";
    render();
    toast("主机配置已更新（仅本次演示；未保存凭据）。");
    return;
  }
  if (action === "host-refresh") {
    const host = hosts.find(h => h.id === Number(id));
    const hostRow = el.closest("tr");
    if (!host || !hostRow) return;
    host.checked = true;
    if (host.online) host.refreshedAt = new Date().toLocaleString();
    $(".badge", hostRow).outerHTML = hostBadge(host);
    const cells = $$(".host-fact", hostRow);
    const details = $$(".compact-host-facts dd", hostRow);
    hostFacts(host).forEach(([, value], index) => {
      cells[index].textContent = value;
      details[index].textContent = value;
    });
    transitionFrom($(".icon", el), { rotate: "-1turn" }, 240);
    return;
  }
  if (action === "host-test") return testHost(id);
  if (action === "host-docker-install")
    return modal(
      "一键安装 Docker",
      I18n.html`<div class="stack"><p>目标主机：web-1 · Debian 13 / amd64 · root</p><p>将添加 Docker CE apt 源与签名密钥，安装 Engine、CLI、containerd、Buildx、Compose，并启动 Docker 服务。</p><p>安装源：mirrors.cloud.tencent.com（腾讯云）或 download.docker.com（官方）。</p><p>仓库密钥须匹配 Docker 官方指纹 9DC8 5822 9FC7 DD38 854A E2D8 8D81 803C 0EBF CD88；不执行 curl | sh，也不设置未知镜像加速器。</p><p class="muted">原型仅展示确认流程，不连接 VPS 或安装软件。</p></div>`,
      button("取消", "close") + button("使用官方源安装", "host-docker-install-demo") + button("使用腾讯云镜像安装", "host-docker-install-demo", "primary"),
    );
  if (action === "host-docker-install-demo") {
    close();
    return toast("原型不执行安装；桌面客户端需通过确认后才会操作 VPS。");
  }
  if (action === "host-mirror-config")
    return modal(
      "配置 Docker Hub 镜像源",
      I18n.html`<div class="stack"><p>将保留 daemon.json 中其他设置，仅将 registry-mirrors 设置为：</p><p class="mono">https://docker.1panel.live<br>https://docker.m.daocloud.io</p><p>操作会重启 Docker；如果有运行中的容器，将阻断而不修改。公共镜像源可能记录镜像名称，生产镜像请优先使用受控 Registry 并固定 digest。</p><p class="muted">原型仅展示确认流程，不连接 VPS 或修改配置。</p></div>`,
      button("取消", "close") + button("确认配置", "host-mirror-demo", "primary"),
    );
  if (action === "host-mirror-demo") {
    close();
    return toast("原型不修改 VPS；桌面客户端需通过确认后才会配置镜像源。");
  }
  if (action === "host-trust") {
    const h = hosts.find((h) => h.id === id);
    h.trustedAddress = h.address;
    h.trustedPort = h.port;
    h.trustedRoute = savedHostRoute(h);
    close();
    return testHost(id);
  }
  if (action === "host-delete") {
    const host = hosts.find((entry) => entry.id === id);
    if (!host) return;
    const count = projects.filter((p) => p.hostIds.includes(id)).length;
    const impact = I18n.msg`${host.name} · ${host.user}@${host.address}:${host.port}。将删除本地演示配置并解除 ${count} 个项目的绑定。VPS 与发布历史会保留。`;
    return modal(
      "删除主机？",
      I18n.html`<p>${esc(I18n.t(impact))}</p>`,
      button("取消", "close") + button("删除", `host-delete-confirm:${id}`, "danger"),
    );
  }
  if (action === "host-delete-confirm") {
    if (state.deploy && deployLocked() && state.deploy.ids.includes(id))
      return toast("存在运行中或待核实的发布，不能删除主机。", true);
    const index = hosts.findIndex((h) => h.id === id);
    if (index === -1) return;
    hosts.splice(index, 1);
    projects.forEach((p) => {
      p.hostIds = p.hostIds.filter((x) => x !== id);
      updateProjectReadiness(p);
    });
    state.selectedHosts = state.selectedHosts.filter((x) => x !== id);
    close();
    render();
    toast("主机演示配置已删除。");
    return;
  }
  if (action === "project-import" || action === "manifest-connect") {
    const sourceHash = location.hash;
    const editing = action === "manifest-connect" ? project() : null;
    try {
      const directory = await ManifestIO.pick();
      let loaded;
      try {
        loaded = await ManifestIO.read(directory);
      } catch (error) {
        if (action !== "manifest-connect" || error.name !== "NotFoundError") throw error;
      }
      if (loaded) await ManifestIO.verifyFiles(directory, loaded.manifest);
      if (action === "manifest-connect" && (location.hash !== sourceHash || !projects.includes(editing))) return;
      const envForm = editing ? $("#env-form") : null;
      if (!loaded) {
        const p = editing;
        p.directoryHandle = directory;
        p.path = directory.name;
        p.manifestSource = null;
        manifestFor(p);
        render();
        if (envForm) $("#env-form")?.replaceWith(envForm);
        toast("项目目录中没有 devingpanel.yaml；完善配置后保存即可创建。");
        return;
      }
      if (projects.some((item) => item.name === loaded.name && (action === "project-import" || item !== editing))) throw new Error("项目名已存在。");
      const p = action === "project-import" ? { id: Date.now(), name: loaded.name, path: directory.name, dockerfile: "", image: "", tag: "", platform: "auto", service: "", hostIds: [], files: [], args: [], env: [], ready: false } : editing;
      if (action === "project-import") {
        projects.push(p);
        useManifest(p, loaded, directory);
      } else {
        connectManifest(p, loaded, directory);
      }
      close();
      location.hash = action === "manifest-connect" ? `#/projects/${p.id}/${state.tab || "build"}` : `#/projects/${p.id}`;
      render();
      if (envForm) $("#env-form")?.replaceWith(envForm);
      toast("已读取项目目录中的 devingpanel.yaml。");
    } catch (error) {
      if (error.name !== "AbortError") toast(error.message || "读取项目配置失败。", true);
    }
    return;
  }
  if (action === "manifest-target-demo")
    return toast("请由管理员预先配置并确认本机目标主机与凭据。");
  if (action.startsWith("manifest-build-") || action.startsWith("manifest-file-") || action.startsWith("manifest-target-") || action.startsWith("manifest-arg-")) {
    const m = manifestFor(project());
    project().manifestErrors = [];
    const [operation, op] = action.slice("manifest-".length).split("-");
    const list = operation === "build" ? m.builds : operation === "file" ? m.files : targetDraftFor(project());
    const index = Number(parts[0]);
    if (operation === "arg") {
      const args = m.builds[index]?.args;
      if (op === "add") args.push(["", ""]);
      else args.splice(Number(parts[1]), 1);
    } else if (op === "add") {
      list.push(operation === "build" ? { service: "", dockerfile: "Dockerfile", image: "", platform: "auto", args: [] } : operation === "target" ? { group: "", host: "" } : "");
    } else if (op === "remove") {
      if (operation === "build" && list.length === 1) return;
      list.splice(index, 1);
    } else {
      const other = index + (op === "up" ? -1 : 1);
      [list[index], list[other]] = [list[other], list[index]];
    }
    render();
    return;
  }
  if (action === "target-save") {
    if (deployLocked()) return;
    const p = project();
    try { p.pendingTargetIds = targetIdsFor(p); }
    catch (error) { return toast(error.message, true); }
    if (JSON.stringify(p.pendingTargetIds) !== JSON.stringify(p.hostIds)) return confirmAction("确认目标绑定变更", targetChangeMessage(p, p.pendingTargetIds), "target-commit", "确认保存");
    el.dataset.action = "target-commit";
    return el.click();
  }
  if (action === "target-commit") {
    if (deployLocked()) return;
    const p = project();
    if (!p.pendingTargetIds) return;
    commitTargets(p, p.pendingTargetIds);
    delete p.pendingTargetIds;
    close();
    render();
    toast("目标主机已保存（仅当前会话）；未写入 devingpanel.yaml。");
    return;
  }
  if (action === "manifest-save" || action === "manifest-save-all") {
    if (deployLocked()) return;
    const p = project(), draft = manifestFor(p);
    const tab = action === "manifest-save-all" ? "all" : state.tab || "build";
    const m = tab === "all" ? structuredClone(draft) : structuredClone(p.manifest);
    if (tab === "build") { m.tag = draft.tag; m.builds = structuredClone(draft.builds); }
    if (tab === "compose") m.files = structuredClone(draft.files);
    const name = tab === "all" || tab === "basic" ? p.nameDraft.trim() : p.manifestName || p.name;
    if (p.manifestSaving) return;
    const issues = validateManifest(p, name, m);
    if (issues.length) return showManifestErrors(p, issues);
    let targetIds = null;
    if (tab === "all") {
      try { targetIds = targetIdsFor(p); }
      catch (error) { return showManifestErrors(p, [{ field: "manifest-group-0", tab: "targets", message: error.message }]); }
    }
    p.pendingManifestSave = { m, name, tab, sourceTab: state.tab, targetIds };
    if (targetIds && JSON.stringify(targetIds) !== JSON.stringify(p.hostIds)) return confirmAction("确认目标绑定变更", targetChangeMessage(p, targetIds), "manifest-commit", "确认保存");
    return commitManifest(p);
  }
  if (action === "manifest-commit") return commitManifest(project());
  if (action === "manifest-discard") {
    const p = project();
    if (p.manifestSaving) return;
    p.manifestDraft = structuredClone(p.manifest);
    p.nameDraft = p.name;
    p.targetDraft = targetRowsFor(p);
    p.manifestErrors = [];
    render();
    return;
  }
  if (action === "project-new") return projectForm();
  if (action === "project-save") {
    const f = $("#project-form");
    if (!f.reportValidity()) return;
    const data = new FormData(f);
    const name = data.get("name").trim();
    if (!name) return toast("项目名不能为空。", true);
    if (projects.some((x) => x.name === name))
      return toast("项目名已存在。", true);
    const p = {
      id: Date.now(),
      name,
      path: "",
      dockerfile: "Dockerfile",
      image: name.toLowerCase(),
      tag: "{git-sha}",
      platform: "auto",
      service: "",
      hostIds: [],
      files: [],
      args: [],
      env: [],
      ready: false,
    };
    manifestFor(p);
    projects.push(p);
    close();
    location.hash = `#/projects/${p.id}/basic`;
    toast("项目草稿已创建，请选择目录并完善部署配置。");
    return;
  }
  if (action === "project-delete")
    return confirmAction(
      "删除项目？",
      "将移除本机项目记录、目标主机绑定和环境变量。项目文件、发布历史及远端服务会保留。",
      `project-delete-confirm:${id}`,
      "删除",
    );
  if (action === "project-delete-confirm") {
    if (state.deploy && deployLocked() && state.deploy.projectId === id)
      return toast("发布尚未结束，不能删除关联项目。", true);
    const projectIndex = projects.findIndex((p) => p.id === id);
    if (projectIndex < 0) return;
    projects.splice(projectIndex, 1);
    close();
    render();
    toast("项目已删除（演示）。");
    return;
  }
  if (action === "project-deploy") {
    if (deployLocked()) {
      location.hash = "#/deploy";
      return toast("请先完成或终止当前发布。", true);
    }
    state.selectedProject = id;
    state.deploy = null;
    state.adjustingTargets = false;
    state.releaseStep = 1;
    if (location.hash === "#/deploy") render();
    else location.hash = "#/deploy";
    return;
  }
  if (action === "env-add") {
    const temp = document.createElement("div");
    temp.innerHTML = kvRows([["", ""]], action === "env-add");
    el.previousElementSibling.append(temp.querySelector(".kv-row"));
    return;
  }
  if (action === "remove-row") {
    el.closest(".kv-row").remove();
    return;
  }
  if (action === "reveal") {
    const value = $('[name="value"]', el.closest(".kv-row"));
    value.type = value.type === "password" ? "text" : "password";
    return;
  }
  if (action === "env-save") {
    if (deployLocked()) return;
    const keys = $$('[name="key"]', $("#env-form")).map((i) => i.value.trim());
    if (
      keys.some((k) => !k || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(k)) ||
      keys.includes("DEVINGPANEL_IMAGE") ||
      new Set(keys).size !== keys.length
    )
      return toast(
        "变量名为空、格式不正确、重复或使用保留键 DEVINGPANEL_IMAGE。",
        true,
      );
    $$('[name="value"]', $("#env-form")).forEach((i) => (i.value = ""));
    toast("已验证变量格式；原型不保存变量值，输入已清空。");
    return;
  }
  if (action === "deploy-adjust-targets" && !state.deploy && state.releaseStep === 2) {
    state.adjustingTargets = !state.adjustingTargets;
    render();
    return;
  }
  if (action === "deploy-select-all" && state.adjustingTargets) {
    const project = projects.find((p) => p.id === state.selectedProject);
    state.selectedHosts = [...project.hostIds];
    render();
    return;
  }
  if (action === "deploy-step" && !state.deploy && (id === 1 || id === 2)) {
    if (id === 2) {
      const project = projects.find((p) => p.id === state.selectedProject);
      if (!project || !projectReady(project)) return;
      state.selectedHosts = [...project.hostIds];
      state.parallel = 1;
    }
    state.adjustingTargets = false;
    state.releaseStep = id;
    render();
    focusReleaseTitle("#release-step-title");
    return;
  }
  if (action === "deploy-new" && !deployLocked()) {
    state.deploy = null;
    state.adjustingTargets = false;
    state.releaseStep = 1;
    render();
    focusReleaseTitle("#release-step-title");
    return;
  }
  if (action === "deploy-start" && !state.deploy && state.releaseStep === 2 && !state.adjustingTargets) return startDeploy();
  if (action === "deploy-stop")
    return confirmAction(
      "终止发布？",
      "不再启动新任务；已在运行的任务完成状态核实后展示。已成功主机不会自动回滚。",
      "deploy-stop-confirm",
      "终止发布",
      true,
    );
  if (action === "deploy-stop-confirm") {
    const d = state.deploy;
    close();
    if (!d) return;
    d.stopping = true;
    state.undoSkip = null;
    const undoButton = $('[data-action="toast-undo"]');
    if (undoButton) removeToast(undoButton.closest(".toast"));
    d.paused = false;
    if (!d.running) {
      finishDeploy(d);
      render();
    } else {
      d.message = "终止请求已接受，等待正在执行的任务达到可确认状态。";
      render();
    }
    return;
  }
  if (action === "deploy-reason")
    return modal(
      "失败原因",
      demoNote() + I18n.html`<div class="notice destructive">${esc(I18n.t(state.deploy?.rows[id]?.reason || "原因未记录，请核查远端容器与 Compose 状态。"))}</div>`,
      button("关闭", "close"),
    );
  if (action === "deploy-copy-diagnosis") {
    const d = state.deploy;
    const lines = d
      ? d.rows
          .filter((r) => ["失败", "待核实"].includes(r.status))
          .map((r) => `${r.name} [${r.status}] ${r.phase}${r.reason ? "：" + r.reason : ""}`)
      : [];
    const text = [
      `${I18n.t("演示发布诊断")} · ${d?.project || ""} · ${d?.tag || ""}`,
      I18n.t("已成功主机不会重复部署，其回滚材料保持可用。"),
      ...lines,
    ].join("\n");
    try {
      await navigator.clipboard.writeText(text);
      toast("诊断已复制。", { tone: "success" });
    } catch {
      toast("浏览器不允许访问剪贴板，请手动选择诊断文字。", true);
    }
    return;
  }
  if (action === "deploy-focus-log") {
    const log = $("#build-log");
    if (log) {
      log.closest("details").open = true;
      log.scrollIntoView({ block: "nearest" });
      log.focus?.();
    }
    return;
  }
  if (action === "toast-undo") {
    const undo = state.undoSkip;
    if (
      !undo ||
      state.deploy !== undo.deploy ||
      undo.deploy.stopping ||
      undo.deploy.rows[undo.index]?.status !== "已跳过"
    ) return;
    const d = undo.deploy;
    const row = d.rows[undo.index];
    Object.assign(row, undo.snapshot);
    state.undoSkip = null;
    removeToast(el.closest(".toast"));
    d.paused = true;
    d.result = "";
    d.tone = "warning";
    d.message = "发布已暂停。请重试失败主机、再次跳过或终止发布。";
    d.logs.push(`[演示] ${row.name}：已撤销跳过，恢复失败状态`);
    toast(I18n.msg`已撤销跳过，${row.name} 恢复为失败状态。`, { tone: "warning" });
    if (!d.rows.some((r) => ["传输中", "部署中", "健康检查中"].includes(r.status))) {
      clearInterval(d.timer);
      d.running = false;
      saveDeployRecord(d);
    }
    render();
    $('[data-action="deploy-retry:' + undo.index + '"]')?.focus({ preventScroll: true });
    return;
  }
  if (action === "deploy-retry" || action === "deploy-skip")
    return resumeDeploy(id, action === "deploy-skip");
  if (action === "deploy-verify") {
    const d = state.deploy;
    if (!d) return;
    const row = d.rows[id];
    if (row?.status !== "待核实") return;
    if (d.scenario === "unknown-healthy") {
      Object.assign(row, { status: "成功", tone: "success", phase: "健康检查通过", reason: "", materials: true });
      d.logs.push(`[演示] ${row.name}：已核实远端健康状态`);
      d.message = "已核实远端健康状态，继续发布。";
      d.paused = d.rows.some((target) => ["失败", "待核实"].includes(target.status));
      d.running = true;
      clearInterval(d.timer);
      d.timer = setInterval(() => deployTick(d), 900);
      render();
      return;
    }
    const interrupted = {
      "上传中断": "上传中断。已核实该版本未启动容器。",
      "镜像加载中断": "镜像加载中断。已核实该版本未启动容器。",
    }[row.phase];
    const reason = interrupted || "容器已启动，但健康检查未通过。";
    Object.assign(row, {
      status: "失败",
      tone: "destructive",
      phase: interrupted ? row.phase : "健康检查失败",
      reason,
    });
    d.logs.push(`[演示] ${row.name}：${reason}`);
    d.message = d.stopping
      ? "远端状态已核实（演示），等待其余已启动任务完成。"
      : "远端状态已核实（演示），可重试或跳过。";
    d.paused = !d.stopping;
    if (d.stopping) finishDeploy(d);
    else saveDeployRecord(d);
    render();
    return;
  }
  if (action === "copy-log") {
    try {
      await navigator.clipboard.writeText(
        state.deploy?.logs.join("\n") || I18n.t("等待开始发布…"),
      );
      toast("日志已复制。", { tone: "success" });
    } catch {
      toast("浏览器不允许访问剪贴板，请选中日志手动复制。", true);
    }
    return;
  }
  if (action === "history-copy-log") {
    const record = history.find((item) => item.id === id);
    if (!record?.logs?.length) return;
    try {
      await navigator.clipboard.writeText(record.logs.join("\n"));
      toast("日志已复制。", { tone: "success" });
    } catch {
      toast("浏览器不允许访问剪贴板，请选中日志手动复制。", true);
    }
    return;
  }
  if (action === "history") return historyDetail(id);
  if (action === "history-resume-batch") {
    const d = state.deploy;
    if (d?.recordId !== id || !d.paused || d.stopping || !d.rows.some((host) => host.status === "等待")) return;
    close();
    if (location.hash !== "#/deploy") location.hash = "#/deploy";
    state.tab = "execute";
    render();
    return;
  }
  if (action === "history-demo") {
    const p = projects.find((item) => item.id === state.id);
    if (!p || history.some((record) => record.projectId === p.id)) return;
    const sample = history.filter((record) => record.projectId === 1).slice(0, 3);
    history.unshift(...sample.map((record, index) => ({
      ...structuredClone(record),
      id: Date.now() + index,
      projectId: p.id,
      project: p.name,
      rows: record.rows.map((host) => ({
        ...structuredClone(host),
        image: `${p.image}:${record.tag}-${host.arch}`,
      })),
    })));
    render();
    return;
  }
  if (action === "rollback") return rollbackDialog(id);
  if (action === "rollback-confirm") {
    const r = history.find((r) => r.id === id);
    const ids = $$('[name="rollback-host"]:checked').map((el) =>
      Number(el.value),
    );
    const selected = rollbackCandidates(r).filter(
      (c) => ids.includes(c.id) && !c.reason,
    );
    if (!selected.length)
      return toast("请选择具有完整历史材料的可回滚主机。", true);
    const results = selected.map((c) => ({
      ...structuredClone(c.previous.row),
      phase: "演示回滚完成",
      elapsed: "3s",
    }));
    history.unshift({
      id: Date.now(),
      time: historyTime(),
      project: r.project,
      projectId: r.projectId,
      tag: "rollback-" + timestamp(),
      result: results.some((h) => h.tone === "warning")
        ? "已启动，未验证就绪"
        : "成功",
      tone: results.some((h) => h.tone === "warning") ? "warning" : "success",
      duration: "3s",
      targets: ids,
      rows: results,
    });
    close();
    render();
    toast(
      I18n.msg`演示回滚完成：${selected.map((c) => c.name).join("、")}，真实 VPS 未发生变化。`,
    );
    return;
  }
  if (action === "logs") return showLogs(arg);
  if (action === "log-bottom") {
    const log = $("#container-log");
    log.scrollTop = log.scrollHeight;
    state.follow = true;
    $('[name="follow"]').checked = true;
    return;
  }
  if (["container-start", "container-stop", "container-restart", "container-delete"].includes(action)) {
    const c = containers.find((item) => item.id === arg);
    if (!c) return;
    const host = hosts.find((item) => item.id === c.host);
    if (!host) return;
    if (action === "container-start")
      return confirmAction("确认容器操作", I18n.msg`确认启动主机 ${esc(host.name)} 上的容器 ${esc(c.name)}？`, `container-confirm:${action}:${arg}`, "启动", true);
    if (action === "container-delete") {
      if (c.state === "running") return;
      return confirmAction("确认容器操作", I18n.msg`将删除主机 ${esc(host.name)} 上的容器 ${esc(c.name)} 及其可写层。镜像和卷会保留。`, `container-confirm:${action}:${arg}`, "删除", true);
    }
    const verb = I18n.t(action === "container-stop" ? "停止" : "重启");
    return confirmAction("确认容器操作", I18n.msg`确认${verb}主机 ${esc(host.name)} 上的容器 ${esc(c.name)}？可能中断服务。`, `container-confirm:${action}:${arg}`, verb, true);
  }
  if (action === "container-confirm") {
    const [op, cid] = [parts[0], parts.slice(1).join(":")];
    const c = containers.find((c) => c.id === cid);
    if (!c) return;
    if (op === "container-delete") {
      if (c.state === "running") return;
      containers.splice(containers.indexOf(c), 1);
    }
    else c.state = op === "container-stop" ? "exited" : "running";
    close();
    render();
    toast("容器操作完成（仅演示）。");
    return;
  }
  if (action === "image-batch" || action === "image-batch-confirm") {
    const host = hosts.find((item) => item.id === state.containerHost);
    if (!host?.online || (action === "image-batch-confirm" && host.id !== id)) return close();
    if (action === "image-batch") {
      const tags = selectedImageTags();
      if (!tags.length) return;
      return modal(
        "批量删除未使用的镜像？",
        demoNote() + I18n.html`<p><strong>${esc(host.name)} · ${esc(host.address)}:${host.port}</strong></p><p>${I18n.t(I18n.msg`待删除标签 · ${tags.length} 个`)}</p>${tags.map((ref) => `<p class="mono" data-image-tag="${esc(ref)}">${esc(ref)}</p>`).join("")}<p>只删除所选标签。镜像没有其他引用时，Docker 会移除镜像。</p>`,
        button("取消", "close") + button("确认删除", `image-batch-confirm:${host.id}`, "danger"),
      );
    }
    const reviewed = $$("#dialog [data-image-tag]").map((item) => item.dataset.imageTag);
    const removed = unusedDemoImages.filter(([ref]) => reviewed.includes(ref) && !state.imagesRemoved.includes(host.id + ref));
    for (const [ref] of removed) state.imagesRemoved.push(host.id + ref);
    close();
    render();
    toast(I18n.msg`${host.name} · 已删除 ${removed.length} 个镜像标签，跳过 ${reviewed.length - removed.length} 个（演示）。`);
    return;
  }
  if (action === "image-delete")
    return confirmAction(
      "删除镜像？",
      I18n.msg`将移除镜像标签 ${esc(arg)}。容器和发布记录引用的镜像受到保护。`,
      `image-delete-confirm:${arg}`,
      "删除",
      true,
    );
  if (action === "image-delete-confirm") {
    state.imagesRemoved.push(state.containerHost + arg);
    close();
    render();
    toast("镜像已删除（演示）。");
    return;
  }
  if (action === "image-prune" || action === "image-prune-confirm") {
    const host = hosts.find((item) => item.id === state.containerHost);
    if (!host?.online || (action === "image-prune-confirm" && id !== host.id)) return close();
    const key = host.id + demoDanglingImage;
    if (state.imagesRemoved.includes(key))
      return toast("当前主机没有可清理的悬空镜像。如需删除未使用的镜像，请勾选后点击「批量删除」。");
    if (action === "image-prune")
      return modal(
        "清理悬空镜像？",
        demoNote() + I18n.html`<p><strong>${esc(host.name)} · ${esc(host.address)}:${host.port}</strong></p><p>待清理镜像 · 1 个</p><p class="mono">${demoDanglingImage}</p><p>清理前会再次检查，跳过已添加标签或被容器、发布记录引用的镜像。</p>`,
        button("取消", "close") + button("确认清理", `image-prune-confirm:${host.id}`, "danger"),
      );
    state.imagesRemoved.push(key);
    close();
    render();
    toast(I18n.msg`${host.name} · 已清理 1 个悬空镜像，跳过 0 个（演示）。`);
    return;
  }
  if (["prune", "prune-confirm-dialog", "prune-confirm"].includes(action)) {
    const host = hosts.find((item) => item.id === id);
    if (!host) return close();
    const scope = I18n.html`<p class="cleanup-target"><strong>清理对象</strong> ${esc(host.name)} <span class="muted mono">${esc(host.address)}</span></p>`;
    if (action === "prune-confirm") {
      close();
      toast(I18n.msg`${host.name} · 演示清理完成：实际释放 308 MB（模拟数据）。`);
      return;
    }
    if (action === "prune-confirm-dialog")
      return modal(
        "确认清理所选主机的 Docker",
        scope + demoNote() + I18n.html`<p>此操作可能影响其他项目，也可能删除未被容器引用但仍用于回滚的无标签镜像。发布历史镜像清理请使用设置中的独立入口。</p>`,
        button("取消", "close") + button("确认清理", `prune-confirm:${id}`, "danger"),
      );
    return modal(
      "清理所选主机磁盘",
      I18n.html`<div class="stack">${scope}<div class="notice warning">清理范围是此主机的 Docker 实例，可能影响该主机上的其他项目。不清理卷。</div><p class="muted">docker system df · 演示预估</p>${table(
        ["资源", "预估可回收"],
        [
          ["悬空镜像", "120 MB"],
          ["停止容器", "32 MB"],
          ["未使用网络", "—"],
          ["构建缓存", "256 MB"],
        ].map((cells) => row(cells.map(I18n.t))),
      )}<small class="muted">镜像估值包含未使用的带标签镜像。实际释放空间以清理结果为准。</small></div>`,
      button("取消", "close") +
        button("继续确认", `prune-confirm-dialog:${id}`, "danger"),
    );
  }
  if (action === "managed-clean") {
    const preview = managedCleanupPreview();
    return modal(
      "清理托管历史镜像",
      I18n.html`<div class="stack"><p class="muted">按当前会话发布历史和保留数计算；不执行 docker system prune 或远端清理。</p><p>受保护版本：${preview.protectedCount} · 待处理版本：${preview.candidates.length}</p>${preview.candidates.length ? table(
        ["主机", "项目", "待清理版本", "状态"],
        preview.candidates.map(({ host, project, record, eligible }) => row([esc(host.name), esc(project.name), esc(record.tag), eligible ? I18n.t("可清理（演示）") : I18n.t("离线，待重连")])),
      ) : I18n.t('<div class="notice muted">当前没有超出保留数的已完成版本。</div>')}<div class="notice warning">真实清理还需核对远端镜像、引用及版本目录；此页面仅更新演示历史状态。</div></div>`,
      button("取消", "close") +
        button("演示清理中断", "managed-clean-interrupted", "secondary", preview.candidates.some((item) => item.eligible) ? "" : "disabled") +
        button("确认清理", "managed-clean-confirm", "primary", preview.candidates.some((item) => item.eligible) ? "" : "disabled"),
      true,
    );
  }
  if (action === "managed-clean-interrupted") {
    const candidate = managedCleanupPreview().candidates.find((item) => item.eligible);
    if (!candidate) return;
    candidate.entry.cleanup = "unknown";
    appendCleanupLog(candidate.record, "版本材料开始清理，结果待核对。");
    close();
    historyDetail(candidate.record.id);
    return;
  }
  if (["history-cleanup-verify", "history-cleanup-resume", "history-cleanup-resume-cancel", "history-cleanup-resume-confirm"].includes(action)) {
    const record = history.find((item) => item.id === Number(parts[0]));
    const entry = record?.rows.find((item) => item.id === Number(parts[1]));
    if (entry?.cleanup !== "unknown" || !hosts.some((item) => item.id === entry.id)) return;
    if (action === "history-cleanup-verify") {
      entry.cleanupVerified = true;
    } else if (!entry.cleanupVerified) {
      return;
    } else if (action === "history-cleanup-resume") {
      return modal(
        "继续清理版本材料",
        I18n.html`<p>${esc(record.project)} · ${esc(record.tag)}</p><p>${esc(entry.name)}</p><p>确认删除该版本剩余的清理材料？</p>`,
        button("取消", `history-cleanup-resume-cancel:${record.id}:${entry.id}`, "secondary") +
          button("确认清理", `history-cleanup-resume-confirm:${record.id}:${entry.id}`, "danger"),
      );
    } else if (action === "history-cleanup-resume-confirm") {
      entry.materials = false;
      entry.cleanup = "已清理（演示）";
      appendCleanupLog(record, "版本材料已清理。");
    }
    if (action !== "history-cleanup-verify") $("#dialog").close();
    historyDetail(record.id);
    return;
  }
  if (action === "managed-clean-confirm") {
    const preview = managedCleanupPreview();
    const eligible = preview.candidates.filter((item) => item.eligible);
    eligible.forEach(({ record, entry }) => {
      appendCleanupLog(record, "版本材料开始清理，结果待核对。");
      entry.materials = false;
      entry.cleanup = "已清理（演示）";
      appendCleanupLog(record, "版本材料已清理。");
    });
    close();
    render();
    toast(I18n.msg`演示历史材料已标记清理 ${eligible.length} 项；未操作 VPS。`);
    return;
  }
  if (action === "registry-test") {
    const address = $('[name="registry"]').value.trim();
    if (!address) return toast("请填写 Registry 地址。", true);
    $('[name="registry-token"]').value = "";
    toast("仅演示登录检查；未验证凭据或更改传输方式。");
    return;
  }
  if (action === "registry-save") {
    if (deployLocked()) return toast("发布尚未结束，不能修改镜像仓库配置。", true);
    const address = $('[name="registry"]').value.trim();
    if (!/^[a-z0-9.-]+(?::[0-9]{1,5})?$/i.test(address)) return toast("请填写 HTTPS Registry 域名，可包含端口。", true);
    state.registryAddress = address;
    state.registryUser = $('[name="registry-user"]').value.trim();
    state.registryDraftAddress = state.registryAddress;
    state.registryDraftUser = state.registryUser;
    state.registryConfigured = true;
    $('[name="registry-token"]').value = "";
    render();
    toast("仓库配置已保存到会话演示；令牌未保存。");
    return;
  }
  if (action === "registry-remove") {
    if (deployLocked()) return toast("发布尚未结束，不能修改镜像仓库配置。", true);
    return confirmAction("移除镜像仓库配置？", "移除当前会话中的地址和用户名，发布方式切回 SSH 直连。原型未保存令牌。", "registry-remove-confirm", "移除配置");
  }
  if (action === "registry-remove-confirm") {
    if (deployLocked()) return toast("发布尚未结束，不能修改镜像仓库配置。", true);
    Object.assign(state, { registry: false, registryConfigured: false, registryAddress: "", registryUser: "", registryDraftAddress: "", registryDraftUser: "" });
    close();
    render();
    return toast("镜像仓库配置已移除；发布方式为 SSH 直连（演示）。");
  }
  if (action === "docker-detect") {
    toast(
      state.docker
        ? "检测完成：Docker 可用（演示）。"
        : "未检测到 Docker，请查看安装指引。",
      !state.docker,
    );
    return;
  }
  if (action === "native-folder")
    return toast(
      "浏览器原型不支持打开系统文件夹；桌面客户端将调用原生文件管理器。",
    );
});
document.addEventListener("change", (e) => {
  const el = e.target;
  const name = el.name;
  if (name === "screen-language") {
    ScreenLock.setLanguage(el.value);
    return;
  }
  if (ScreenLock.isLocked) return;
  if (name === "screen-interval") {
    ScreenLock.onIntervalChange(el);
    return;
  }
  if (name === "language") {
    I18n.setLocale(el.value);
    $("#toasts").replaceChildren();
    render();
    toast("语言已更新。");
    return;
  }
  if (!state.docker) return;
  if (name === "settings-section") {
    location.hash = `#/settings/${el.value}`;
    return;
  }
  if (
    name.startsWith("s3-") ||
    name.startsWith("backup-") ||
    el.id === "backup-file"
  ) {
    BackupUI.handleChange(el);
    return;
  }
  if (name === "host-group") {
    state.group = el.value;
    render();
  }
  if (name === "theme") {
    theme(el.value);
    toast("主题已保存。");
  }
  if (name === "auth" || name === "connection-mode") updateHostForm();
  if (name === "sensitive" && !el.checked) {
    toast(
      "关闭敏感标记后，实际客户端将以非秘密配置写入 SQLite。原型不会保存此值。",
    );
  }
  if (name === "deploy-project") {
    if (deployLocked()) return render();
    const p = projects.find((p) => p.id === Number(el.value));
    state.selectedProject = p.id;
    state.deploy = null;
    state.parallel = 1;
    render();
  }
  if (name === "deploy-target") {
    const id = Number(el.value);
    if (el.checked) {
      state.selectedHosts = [...state.selectedHosts, id];
    } else {
      state.selectedHosts = state.selectedHosts.filter((target) => target !== id);
    }
    render();
  }
  if (name === "parallel") state.parallel = Number(el.value);
  if (name === "image-tag" || name === "image-all") {
    const all = $('input[name="image-all"]');
    const rows = $$('input[name="image-tag"]');
    if (name === "image-all") rows.forEach((item) => { item.checked = all.checked; });
    const count = selectedImageTags().length;
    all.checked = count === rows.length;
    all.indeterminate = count > 0 && count < rows.length;
    const remove = $('[data-action="image-batch"]');
    remove.disabled = count === 0;
    remove.textContent = I18n.t(I18n.msg`批量删除（${count}）`);
    return;
  }
  if (name === "container-host")
    location.hash = `#/containers/${el.value}/${state.tab || "containers"}`;
  if (name === "retention") {
    state.keepCustom = el.value === "custom";
    if (!state.keepCustom) state.keep = Number(el.value);
    render();
    if (!state.keepCustom) toast("保留策略已更新（演示）。");
  }
  if (name === "retention-custom") {
    if (!el.reportValidity()) return;
    state.keep = Number(el.value);
    render();
    toast("保留策略已更新（演示）。");
  }
  if (name === "host-collection-interval") {
    state.hostCollectionCustom = el.value === "custom";
    if (!state.hostCollectionCustom) state.hostCollectionIntervalSeconds = Number(el.value);
    render();
    if (!state.hostCollectionCustom) toast("主机数据采集间隔已更新（演示）。");
  }
  if (name === "host-collection-custom") {
    if (!el.reportValidity()) return;
    state.hostCollectionIntervalSeconds = Number(el.value);
    render();
    toast("主机数据采集间隔已更新（演示）。");
  }
  if (name === "registry-enabled") {
    if (deployLocked() || !state.registryConfigured) return;
    state.registry = el.checked;
    toast("发布传输方式已更新（演示）。");
  }
  if (name === "auto-cleanup") {
    state.autoCleanup = el.checked;
    render();
    toast("自动清理设置已更新（演示）。");
  }
  if (name === "registry") state.registryDraftAddress = el.value.trim();
  if (name === "registry-user") state.registryDraftUser = el.value;
  if (name === "env-scope") {
    $$('[name="value"]', $("#env-form")).forEach((i) => (i.value = ""));
    toast("已切换配置范围；原型不保存变量值。");
  }
  if (name.startsWith("threshold-") || name === "alert-duration") {
    if (!el.reportValidity()) return;
    if (name === "alert-duration") state.alerts.duration = el.value;
    else state.alerts[name.slice("threshold-".length)] = Number(el.value);
    toast("告警配置已更新（演示，不发送系统通知）。");
  }
  if (name === "follow") {
    state.follow = el.checked;
    if (state.follow) {
      const log = $("#container-log");
      log.scrollTop = log.scrollHeight;
    }
  }
  if (name === "project-group") {
    const p = project();
    const chosen = hosts.filter((h) => h.group === el.value);
    $("#target-list").innerHTML = table(
      ["顺序", "选择", "状态", "主机名", "地址", "分组"],
      chosen.map((h, i) =>
        row([
          I18n.html`<span>${i + 1}</span>`,
          I18n.html`<input type="checkbox" name="target" value="${h.id}" ${p.hostIds.includes(h.id) ? "checked" : ""} aria-label="选择 ${esc(h.name)}">`,
          badge(
            h.online ? "在线" : "离线",
            h.online ? "success" : "destructive",
          ),
          esc(h.name),
          esc(h.address),
          esc(h.group),
        ]),
      ),
    );
  }
});
document.addEventListener(
  "toggle",
  (e) => {
    const m = e.target;
    if (!m.matches("details.menu")) return;
    const list = $(".menu-list", m);
    list.removeAttribute("data-positioned");
    if (!m.open) return;
    const rect = $("summary", m).getBoundingClientRect();
    list.style.left =
      Math.max(
        8,
        Math.min(
          innerWidth - list.offsetWidth - 8,
          rect.right - list.offsetWidth,
        ),
      ) + "px";
    const top = rect.bottom + list.offsetHeight > innerHeight - 8
      ? rect.top - list.offsetHeight
      : rect.bottom;
    list.style.top = Math.max(8, Math.min(top, innerHeight - list.offsetHeight - 8)) + "px";
    list.setAttribute("data-positioned", "");
  },
  true,
);
document.addEventListener("input", (e) => {
  if (e.target.form?.id === "host-form") clearHostFieldError(e.target);
  // Toggle row visibility in place: rebuilding #content would drop IME
  // composition, caret and focus on every keystroke.
  if (e.target.name === "host-filter") {
    state.hostQuery = e.target.value;
    applyFilter("host");
  } else if (e.target.name === "container-filter") {
    state.containerQuery = e.target.value;
    applyFilter("container");
  }
});
document.addEventListener("compositionend", (e) => {
  if (e.target.name === "host-filter") applyFilter("host");
  else if (e.target.name === "container-filter") applyFilter("container");
});
document.addEventListener("contextmenu", (e) => {
  const tr = e.target.closest("tr[data-context]");
  const menuEl = $("#context-menu");
  if (!tr || !menuEl) return;
  e.preventDefault();
  const [type, rawId] = tr.dataset.context.split(":");
  let items = "";
  if (type === "host") {
    items = hostMenuItems(Number(rawId)).join("");
  } else if (type === "project") {
    const id = Number(rawId);
    const p = projects.find((item) => item.id === id);
    items = button("发布", `project-deploy:${id}`, "ghost", !projectReady(p) ? "disabled" : "") + go("编辑", `projects/${id}/basic`, "ghost") + button("删除", `project-delete:${id}`, "ghost destructive");
  } else if (type === "container") {
    const c = containers.find((item) => item.id === rawId);
    if (!c) return;
    items = button("日志", `logs:${c.id}`, "ghost") + (c.state === "running" ? button("停止", `container-stop:${c.id}`, "ghost") : button("启动", `container-start:${c.id}`, "ghost")) + button("重启", `container-restart:${c.id}`, "ghost") + button("删除", `container-delete:${c.id}`, "ghost destructive", c.state === "running" ? "disabled" : "");
  }
  if (!items) return;
  menuEl.innerHTML = items;
  menuEl.hidden = false;
  menuEl.style.left = Math.min(innerWidth - menuEl.offsetWidth - 8, Math.max(8, e.clientX)) + "px";
  menuEl.style.top = Math.min(innerHeight - menuEl.offsetHeight - 8, Math.max(8, e.clientY)) + "px";
});
document.addEventListener("click", (e) => {
  $$("details.menu[open]").forEach((m) => {
    if (!m.contains(e.target)) m.open = false;
  });
  const cm = $("#context-menu");
  if (cm && !cm.hidden) cm.hidden = true;
});
document.addEventListener("pointerdown", () => {
  lastInputWasKeyboard = false;
  $("#content").classList.remove("programmatic-focus");
});
$("#content").addEventListener("focusout", (e) => {
  if (!$("#content").contains(e.relatedTarget))
    $("#content").classList.remove("programmatic-focus");
});
document.addEventListener("keydown", (e) => {
  if (["Tab", "Enter", " ", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) {
    lastInputWasKeyboard = true;
    if (document.activeElement?.closest?.("#content"))
      $("#content").classList.remove("programmatic-focus");
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    openCommandPalette();
    return;
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s" && state.route === "projects" && state.id) {
    e.preventDefault();
    $('.project-save-bar .primary')?.click();
    return;
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "l" && ScreenLock.isEnabled()) {
    e.preventDefault();
    $('[data-action="screen-lock"]')?.click();
    return;
  }
  const tab = e.target.closest('.tabs [role="tab"]');
  if (tab && ["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) {
    const items = $$('[role="tab"]', tab.parentElement).filter((item) => !item.disabled);
    const index = items.indexOf(tab);
    let next = index;
    if (e.key === "Home") next = 0;
    else if (e.key === "End") next = items.length - 1;
    else if (e.key === "ArrowRight") next = (index + 1) % items.length;
    else next = (index - 1 + items.length) % items.length;
    e.preventDefault();
    items[next].click();
    return;
  }
  if (e.key === "Escape") {
    $$("details.menu[open]").forEach((m) => (m.open = false));
    const cm = $("#context-menu");
    if (cm && !cm.hidden) cm.hidden = true;
    setNavDrawer(false);
  }
});
window.addEventListener("resize", () => {
  $$("details.menu[open]").forEach((m) => (m.open = false));
  if (innerWidth >= 768 && $("#sidebar").classList.contains("open"))
    setNavDrawer(false, false);
});
$$("dialog").forEach((d) =>
  d.addEventListener("close", () => {
    if (d.open) return;
    if (d.id === "sheet") clearInterval(logTimer);
    const clear = () => { if (!d.open) d.replaceChildren(); };
    const exit = d.getAnimations().find((item) => item.transitionProperty === "opacity");
    if (exit && !d.querySelector("input, textarea")) exit.finished.then(clear, clear);
    else clear();
  }),
);
$("#dialog").addEventListener("cancel", () => BackupUI.onClose());
$("#dialog").addEventListener("cancel", () => ScreenLock.onDialogDismiss());
window.addEventListener("hashchange", () => {
  if (location.hash !== renderedHash) parseRoute();
});
parseRoute();
ScreenLock.init();
