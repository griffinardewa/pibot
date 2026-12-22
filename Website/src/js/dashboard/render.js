function nodeKey(node) {
  if (node.nodeType !== 1) return "";
  if (node.id) return "id:" + node.id;
  for (const attr of node.attributes) {
    if (attr.name.startsWith("data-") && attr.value) return attr.name + ":" + attr.value;
  }
  if (["TR", "LI", "ARTICLE"].includes(node.tagName)) {
    const child = node.querySelector("[data-u-info], [data-del-sch], [data-g-inspect], [data-rename-bot]");
    if (child) return node.tagName + ":" + nodeKey(child);
  }
  return "";
}

function compatible(a, b) {
  return a.nodeType === b.nodeType &&
    (a.nodeType !== 1 || (a.namespaceURI === b.namespaceURI && a.localName === b.localName));
}

function patchNode(current, next) {
  if (current.isEqualNode(next)) return;
  if (current.nodeType === 3 || current.nodeType === 8) {
    if (current.data !== next.data) current.data = next.data;
    return;
  }
  if (current.nodeType !== 1) return;
  const focused = current === document.activeElement;
  const isInput = current instanceof HTMLInputElement || current instanceof HTMLTextAreaElement;
  const keepValue = isInput && (focused || current.value !== current.defaultValue);
  const value = keepValue ? current.value : null;
  const keepChecked = current instanceof HTMLInputElement && current.checked !== current.defaultChecked;
  const checked = keepChecked ? current.checked : null;
  const selection = current instanceof HTMLSelectElement && focused ? current.value : null;
  const keepOpen = current instanceof HTMLDetailsElement;
  for (const attr of Array.from(current.attributes)) {
    if ((keepOpen && attr.name === "open") || (keepValue && attr.name === "value") ||
        (keepChecked && attr.name === "checked")) continue;
    if (!next.hasAttribute(attr.name)) current.removeAttribute(attr.name);
  }
  for (const attr of next.attributes) {
    if ((keepOpen && attr.name === "open") || (keepValue && attr.name === "value") ||
        (keepChecked && attr.name === "checked")) continue;
    if (current.getAttribute(attr.name) !== attr.value) {
      if (attr.namespaceURI) current.setAttributeNS(attr.namespaceURI, attr.name, attr.value);
      else current.setAttribute(attr.name, attr.value);
    }
  }
  if (!(focused && current.isContentEditable)) patchChildren(current, next);
  if (keepValue) current.value = value;
  if (keepChecked) current.checked = checked;
  if (selection !== null) current.value = selection;
}

function patchChildren(parent, source) {
  const old = Array.from(parent.childNodes);
  const keyed = new Map();
  for (const node of old) {
    const key = nodeKey(node);
    if (key && !keyed.has(key)) keyed.set(key, node);
  }
  const used = new Set();
  let cursor = parent.firstChild;
  for (const next of Array.from(source.childNodes)) {
    const key = nodeKey(next);
    let current = key ? keyed.get(key) : cursor;
    if (!current || used.has(current) || !compatible(current, next) ||
        (!key && nodeKey(current))) current = null;
    if (!current) {
      current = next.cloneNode(true);
      parent.insertBefore(current, cursor);
    } else {
      if (current !== cursor) parent.insertBefore(current, cursor);
      patchNode(current, next);
    }
    used.add(current);
    cursor = current.nextSibling;
  }
  for (const node of old) if (!used.has(node) && node.parentNode === parent) node.remove();
}

export function renderDashboardHtml(target, html) {
  if (!target) return html;
  const source = target.cloneNode(false);
  source.innerHTML = html;
  if (target.innerHTML === source.innerHTML) return html;
  if (target instanceof HTMLSelectElement) {
    const selected = source.querySelector("option[selected]")?.value;
    patchChildren(target, source);
    if (selected !== undefined && document.activeElement !== target) target.value = selected;
    return html;
  }
  if (!target.closest(".workspace-section") || target.matches("textarea, input")) {
    target.innerHTML = html;
    return html;
  }
  patchChildren(target, source);
  return html;
}
