"use strict";

const esc = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
const paths = {
  lock: '<rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>',
  download: '<path d="M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5"/>',
  upload: '<path d="M12 16V4m-5 5 5-5 5 5M4 16v5h16v-5"/>',
  cloud: '<path d="M6 18a4 4 0 0 1-1-8 7 7 0 0 1 13-2 5 5 0 0 1 0 10H6Z"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
  server:
    '<rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.01M7 17.5h.01M11 6.5h6M11 17.5h6"/>',
  folder:
    '<path d="M3 7V5a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/>',
  rocket:
    '<path d="M12 16 8 12c2-6 7-9 13-9 0 6-3 11-9 13ZM8 12H3l4-6h5M12 16v5l6-4v-5M5 16l-2 5 5-2"/><circle cx="16" cy="8" r="1.5"/>',
  box: '<path d="m12 3 9 5v9l-9 5-9-5V8l9-5ZM3 8l9 5 9-5M12 13v9M7.5 5.5l9 5"/>',
  settings:
    '<path d="m9 3-1 3-3 1-2 3 2 2-1 3 2 3 3-1 2 3h3l1-3 3-1 2-3-2-2 1-3-2-3-3 1-2-3H9Z"/><circle cx="11.5" cy="11.5" r="3"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1 1M18 18l1 1M5 19l1-1M18 6l1-1"/>',
  moon: '<path d="M20.9 13A9 9 0 0 1 11 3.1 9 9 0 1 0 20.9 13Z"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  close: '<path d="m6 6 12 12M6 18 18 6"/>',
  refresh:
    '<path d="M20 11a8 8 0 0 0-14-5L3 9M3 3v6h6M4 13a8 8 0 0 0 14 5l3-3M15 15h6v6"/>',
  chevron: '<path d="m9 5 7 7-7 7"/>',
  up: '<path d="m6 14 6-6 6 6"/>',
  down: '<path d="m6 10 6 6 6-6"/>',
  trash: '<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7"/>',
  check: '<path d="m5 12 4 4L19 6"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/>',
  alert: '<path d="m12 3 10 18H2L12 3ZM12 9v5M12 17h.01"/>',
  terminal: '<path d="m4 6 6 6-6 6M12 18h8"/>',
  eye: '<path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/>',
  pencil: '<path d="M12 20h9M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  copy: '<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V3H3v13h5"/>',
  shield:
    '<path d="m12 3 8 3v6c0 5-8 9-8 9s-8-4-8-9V6l8-3Z"/><path d="m8 12 3 3 5-6"/>',
  panelLeft: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  dockBottom: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 14h18"/>',
};
const icon = (name) =>
  I18n.html`<svg class="icon" viewBox="0 0 24 24" aria-hidden="true">${paths[name] || paths.box}</svg>`;
const button = (label, action, variant = "", extra = "", localize = true) =>
  I18n.html`<button type="button" class="${variant}" data-action="${action}" ${I18n.t(extra)}>${localize ? I18n.t(label) : label}</button>`;
const ib = (name, label, action, extra = "") =>
  button(
    icon(name),
    action,
    "ghost icon-btn",
    `aria-label="${I18n.t(label)}" title="${I18n.t(label)}" ${extra}`,
  );
const demoNote = () => I18n.html`<p class="demo-note muted">本页数据为演示数据，不连接真实 VPS。</p>`;
const badge = (label, tone = "muted") =>
  I18n.html`<span class="badge ${tone}"><span class="dot"></span>${esc(I18n.t(label))}</span>`;
const progress = (n, tone = "") =>
  I18n.html`<div class="progress ${tone}" role="progressbar" aria-valuenow="${n}" aria-valuemin="0" aria-valuemax="100" aria-label="进度"><span style="width:${n}%"></span></div>`;
const field = (label, control, hint = "") =>
  I18n.html`<label class="field">${I18n.t(label)}${control}${hint ? I18n.html`<small>${I18n.t(hint)}</small>` : ""}</label>`;
const input = (name, value = "", attrs = "") =>
  I18n.html`<input name="${name}" value="${esc(value)}" ${I18n.t(attrs)}>`;
const select = (name, values, selected = "", attrs = "") =>
  I18n.html`<select name="${name}" ${I18n.t(attrs)}>${values
    .map((v) => {
      const [value, text] = Array.isArray(v) ? v : [v, v];
      const userData =
        (name === "service" && value !== "") ||
        [
          "deploy-project",
          "container-host",
          "project-group",
          "language",
          "screen-language",
        ].includes(name) ||
        (name === "host-group" && value !== "all") ||
        (name === "env-scope" && value !== "common");
      return I18n.html`<option value="${esc(value)}" ${String(value) === String(selected) ? "selected" : ""}>${esc(userData ? text : I18n.t(text))}</option>`;
    })
    .join("")}</select>`;
const card = (title, description, content) =>
  I18n.html`<section class="card"><div class="card-head"><h2>${I18n.t(title)}</h2>${description ? I18n.html`<p class="muted">${I18n.t(description)}</p>` : ""}</div><div class="pad">${content}</div></section>`;
const table = (headers, rows) =>
  I18n.html`<div class="table-wrap"><table><thead><tr>${headers.map((h) => I18n.html`<th scope="col" ${h === "操作" ? 'class="action-col"' : ""}>${I18n.t(h)}</th>`).join("")}</tr></thead><tbody>${rows.join("")}</tbody></table></div>`;
const row = (cells, attrs = "") =>
  I18n.html`<tr ${attrs}>${cells.map((c, i) => I18n.html`<td${i === cells.length - 1 && String(c).includes('class="actions"') ? ' class="action-col"' : ""}>${c?.i18nParts ? I18n.t(c) : c}</td>`).join("")}</tr>`;
const tabs = (items, active, action = "tab") => {
  const strip = I18n.html`<div class="tabs" role="tablist">${items.map(([id, label]) => button(label, `${action}:${id}`, "", `role="tab" id="${action}-${id}" aria-controls="${action}-panel-${id}" aria-selected="${id === active}" tabindex="${id === active ? 0 : -1}"`)).join("")}</div><small class="muted tab-scroll-hint" hidden>横向滚动查看更多页签</small>`;
  const inactivePanels = items.filter(([id]) => id !== active).map(([id]) => tabPanel(id, "", action, true)).join("");
  return I18n.html`<div class="tabs-wrap">${strip}${inactivePanels}</div>`;
};
const tabPanel = (id, content, action = "tab", hidden = false) =>
  `<div class="tab-panel" role="tabpanel" id="${action}-panel-${id}" aria-labelledby="${action}-${id}"${hidden ? " hidden" : ' tabindex="0"'}>${content}</div>`;
const menu = (items) =>
  I18n.html`<details class="menu"><summary aria-label="更多操作">${icon("more")}</summary><div class="menu-list">${items.join("")}</div></details>`;
