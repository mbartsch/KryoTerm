const workspace = document.querySelector("#workspace");
const tabs = document.querySelector("#tabs");
const registry = document.querySelector("#registry");
const connection = document.querySelector("#connection");
const notice = document.querySelector("#notice");
const sessions = new Map();
let active;
let split;
let orientation = "horizontal";
let splitRatio = 50;
let data;

async function api(path, method = "GET", body) {
  const response = await fetch("/api/" + path, {
    method, body, headers: { "X-KryoTerm": "workspace" },
  });
  if (!response.ok) throw new Error((await response.text()).trim());
  if (response.headers.get("Content-Type")?.includes("application/json")) return response.json();
}

function request(path = "", method = "GET", body) {
  return api("sessions" + path, method, body);
}
function report(error) {
  notice.textContent = error.message;
  notice.hidden = false;
}

function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text) node.textContent = text;
  if (className) node.className = className;
  return node;
}

function button(text, action) {
  const node = element("button", text);
  node.type = "button";
  node.addEventListener("click", () => Promise.resolve().then(action).catch(report));
  return node;
}

function register(info) {
  if (sessions.has(info.id)) return;
  const pane = element("section", "", "pane");
  pane.setAttribute("aria-label", info.title);
  const bar = element("div", "", "pane-bar");
  const state = element("span", "Running", "pane-state");
  const screen = info.interactive ? new Terminal({ fontFamily: "Consolas, Menlo, monospace" }) : null;
  const output = element(screen ? "div" : "pre", "", screen ? "terminal-screen" : "");
  if (!screen) output.tabIndex = 0;
  output.setAttribute("aria-label", "Session output");
  const form = element("form");
  const input = element("input");
  input.setAttribute("aria-label", "Command for " + info.title);
  input.autocomplete = "off";
  input.spellcheck = false;
  const send = element("button", "Send");
  let pendingInput = Promise.resolve();
  function write(text) {
    let bytes = text;
    if (typeof text === "string") {
      bytes = info.latin1
        ? Uint8Array.from(text, character => character.codePointAt(0) <= 255 ? character.codePointAt(0) : 63)
        : new TextEncoder().encode(text);
    }
    const result = pendingInput.then(async () => {
      for (let offset = 0; offset < bytes.length; offset += 32768) {
        await request("/" + info.id, "POST", bytes.subarray(offset, offset + 32768));
      }
    });
    pendingInput = result.catch(() => {});
    return result;
  }
  form.append(input, send);
  form.addEventListener("submit", async event => {
    event.preventDefault();
    send.disabled = true;
    const command = input.value;
    try {
      await write(command + (screen ? "\r" : "\n"));
      if (input.value === command) input.value = "";
      input.focus();
    } catch (error) {
      report(error);
    } finally {
      send.disabled = input.disabled;
    }
  });
  const menu = element("details");
  const actions = element("div", "", "menu");
  for (const [label, direction] of [["Split side by side", "horizontal"], ["Split top and bottom", "vertical"]]) {
    actions.append(button(label, async () => {
      menu.open = false;
      active = info.id;
      split = (await create()).id;
      orientation = direction;
      splitRatio = 50;
      render();
      focusSession(sessions.get(split));
    }));
  }
  actions.append(button("Show one pane", () => {
    menu.open = false;
    show(info.id);
  }));
  menu.append(element("summary", "Layout"), actions);
  const reconnect = button("Reconnect", async () => {
    reconnect.disabled = true;
    try {
      const replacement = await request("/" + info.id + "/reconnect", "POST");
      register(replacement);
      show(replacement.id);
      await closeSession(info.id);
    } finally {
      reconnect.disabled = false;
    }
  });
  reconnect.hidden = true;
  bar.append(element("strong", info.title, "pane-title"), state, reconnect, menu,
    button("Close", () => closeSession(info.id)));
  pane.append(bar, output);
  if (!screen) pane.append(form);
  const session = { ...info, pane, state, output, input, send, screen, write, reconnect,
    cursor: 0, decoder: new TextDecoder(), closed: false };
  sessions.set(info.id, session);
  if (screen) {
    updateTerminalOptions(screen);
    session.fit = new FitAddon.FitAddon();
    screen.loadAddon(session.fit);
    screen.onData(text => { if (!session.closed) write(text).catch(report); });
    screen.onBinary(text => {
      if (!session.closed) write(Uint8Array.from(text, character => character.charCodeAt(0))).catch(report);
    });
    screen.onResize(({ rows, cols }) => {
      if (!session.closed) {
        request("/" + info.id + "/resize", "POST", JSON.stringify({ rows, cols })).catch(() => {});
      }
    });
    screen.attachCustomKeyEventHandler(event => {
      if (event.shiftKey && event.key === "Tab") return false;
      if (event.ctrlKey && event.key.toLowerCase() === "c" && screen.hasSelection()) return false;
      return true;
    });
    output.addEventListener("pointerup", () => {
      const selected = screen.getSelection();
      if (selected && data?.settings.copy_on_select) navigator.clipboard.writeText(selected).catch(report);
    });
    output.addEventListener("contextmenu", event => {
      if (session.closed || !data?.settings.right_click_paste || screen.hasSelection()) return;
      event.preventDefault();
      navigator.clipboard.readText().then(text => screen.paste(text)).catch(report);
    });
    session.observer = new ResizeObserver(() => {
      if (output.clientWidth && output.clientHeight) session.fit.fit();
    });
  }
}

async function create(options = {}) {
  const info = await request("", "POST", JSON.stringify(options));
  register(info);
  notice.hidden = true;
  return info;
}

async function closeSession(id) {
  const session = sessions.get(id);
  if (!session) return;
  if (!session.closed && !session.skip_close_confirm && !confirm("Close " + session.title + "?")) return;
  await request("/" + id, "DELETE");
  session.observer?.disconnect();
  session.screen?.dispose();
  sessions.delete(id);
  if (split === id) split = undefined;
  if (active === id) {
    active = split ?? sessions.keys().next().value;
    split = undefined;
  }
  render();
}

function show(id) {
  active = id;
  split = undefined;
  render();
  focusSession(sessions.get(id));
}

function focusSession(session) {
  if (session.screen) session.screen.focus();
  else (session.input.disabled ? session.output : session.input).focus();
}

function mountTerminal(session) {
  if (!session.screen || session.mounted) return;
  session.screen.open(session.output);
  session.mounted = true;
  session.observer.observe(session.output);
  session.fit.fit();
}

function render() {
  tabs.replaceChildren();
  const list = document.querySelector("#session-list");
  list.replaceChildren();
  for (const session of sessions.values()) {
    const tab = button(session.title, () => show(session.id));
    if (session.id === active || session.id === split) tab.setAttribute("aria-current", "true");
    tabs.append(tab);
    const row = element("div", "", "session-row");
    row.append(element("span", session.title),
      button("Open", () => { registry.close(); show(session.id); }),
      button("Close", () => closeSession(session.id)));
    list.append(row);
  }
  if (!sessions.size) list.append(element("p", "No sessions"));
  if (!active) {
    const empty = element("div", "", "empty");
    empty.append(element("h1", "Open a session"),
      element("p", "Start a local shell or connect to an SSH host."));
    workspace.replaceChildren(empty);
    return;
  }
  const pane = sessions.get(active).pane;
  if (split) {
    const layout = element("div", "", "split " + orientation);
    const divider = element("div", "", "divider");
    const secondPane = sessions.get(split).pane;
    const mobile = matchMedia("(max-width: 700px)");
    divider.tabIndex = 0;
    divider.setAttribute("role", "separator");
    divider.setAttribute("aria-label", "Resize terminal panes");
    divider.setAttribute("aria-valuemin", "20");
    divider.setAttribute("aria-valuemax", "80");
    function resize(value) {
      splitRatio = Math.max(20, Math.min(80, value));
      pane.style.flexGrow = String(splitRatio);
      secondPane.style.flexGrow = String(100 - splitRatio);
      divider.setAttribute("aria-valuenow", String(Math.round(splitRatio)));
      divider.setAttribute("aria-orientation", orientation === "vertical" || mobile.matches ? "horizontal" : "vertical");
    }
    divider.addEventListener("pointerdown", event => divider.setPointerCapture(event.pointerId));
    divider.addEventListener("pointermove", event => {
      if (!divider.hasPointerCapture(event.pointerId)) return;
      const bounds = layout.getBoundingClientRect();
      const stacked = orientation === "vertical" || mobile.matches;
      const ratio = stacked ? (event.clientY - bounds.top) / bounds.height
        : (event.clientX - bounds.left) / bounds.width;
      resize(ratio * 100);
    });
    divider.addEventListener("keydown", event => {
      const stacked = orientation === "vertical" || mobile.matches;
      if (event.key === (stacked ? "ArrowUp" : "ArrowLeft")) resize(splitRatio - 5);
      else if (event.key === (stacked ? "ArrowDown" : "ArrowRight")) resize(splitRatio + 5);
      else return;
      event.preventDefault();
    });
    resize(splitRatio);
    layout.append(pane, divider, secondPane);
    workspace.replaceChildren(layout);
  } else {
    workspace.replaceChildren(pane);
  }
  mountTerminal(sessions.get(active));
  if (split) mountTerminal(sessions.get(split));
}

async function readOutput(session) {
  if (session.closed) return;
  let chunk;
  try {
    chunk = await request("/" + session.id + "?after=" + session.cursor);
  } catch (error) {
    if (sessions.has(session.id)) report(error);
    return;
  }
  const output = session.output;
  const atBottom = output.scrollHeight - output.scrollTop - output.clientHeight < 12;
  if (chunk.offset !== session.cursor) {
    session.decoder = new TextDecoder();
    if (session.screen) {
      session.screen.reset();
      session.screen.write("[Earlier output was discarded]\r\n");
    }
    else output.textContent = "[Earlier output was discarded]\n";
  }
  if (chunk.output || chunk.closed) {
    const raw = atob(chunk.output ?? "");
    const bytes = Uint8Array.from(raw, character => character.charCodeAt(0));
    if (session.screen) {
      if (bytes.length > 0) session.screen.write(session.latin1 ? raw : bytes);
    } else {
      const decoded = session.latin1 ? raw : session.decoder.decode(bytes, { stream: !chunk.closed });
      output.textContent = (output.textContent + decoded).slice(-1024 * 1024);
      if (atBottom) output.scrollTop = output.scrollHeight;
    }
  }
  session.cursor = chunk.next;
  if (chunk.closed) {
    session.closed = true;
    session.state.textContent = "Exited";
    session.reconnect.hidden = false;
    session.input.disabled = true;
    session.send.disabled = true;
    if (session.screen) session.screen.options.disableStdin = true;
  }
}

async function poll() {
  await Promise.all([...sessions.values()].map(readOutput));
  setTimeout(poll, 350);
}

document.querySelector("#new").addEventListener("click", async event => {
  const target = event.currentTarget;
  target.disabled = true;
  try {
    show((await create()).id);
  } catch (error) {
    report(error);
  } finally {
    target.disabled = false;
  }
});
document.querySelector("#sessions").addEventListener("click", () => registry.showModal());
document.querySelector("#ssh").addEventListener("click", () => connection.showModal());
const protocol = document.querySelector("#protocol");
const port = document.querySelector("#port");
const destinationInput = document.querySelector("#destination");
function updateConnectionFields() {
  const serial = protocol.value === "serial";
  const telnet = protocol.value === "telnet";
  document.querySelector("#target-label").textContent = serial ? "Serial device" : "Host or SSH config alias";
  document.querySelector("#port-label").textContent = serial ? "Baud rate" : "Port";
  document.querySelector("#ssh-hint").hidden = serial || telnet;
  destinationInput.placeholder = serial ? "COM3 or /dev/ttyUSB0" : telnet ? "example.com" : "user@example.com";
  if (serial) {
    destinationInput.setAttribute("list", "serial-devices");
    api("serial").then(devices => {
      document.querySelector("#serial-devices").replaceChildren(...(devices ?? []).map(device => new Option(device)));
    }).catch(report);
  } else {
    destinationInput.removeAttribute("list");
  }
  port.placeholder = serial ? "9600" : telnet ? "23" : "22";
  port.max = serial ? "4000000" : "65535";
  port.value = "";
}
protocol.addEventListener("change", updateConnectionFields);
updateConnectionFields();
document.querySelector("#cancel-connect").addEventListener("click", () => connection.close());
document.querySelector("#connect").addEventListener("submit", async event => {
  event.preventDefault();
  const form = event.currentTarget;
  const submit = form.querySelector("[type=submit]");
  const errorMessage = document.querySelector("#connection-error");
  const destination = destinationInput.value.trim();
  errorMessage.hidden = true;
  submit.disabled = true;
  try {
    if (!destination) throw new Error("Enter an SSH host or config alias");
    const type = protocol.value;
    const number = Number(port.value);
    if (type === "sftp") {
      connection.close();
      openFiles({ destination, port: number }, destination);
      form.reset();
      updateConnectionFields();
      return;
    }
    const options = type === "serial" ? { protocol: type, address: destination, baud: number }
      : { protocol: type === "sftp" ? "ssh" : type, address: destination, port: number, sftp: type === "sftp" };
    const info = await create(options);
    connection.close();
    show(info.id);
    form.reset();
    updateConnectionFields();
  } catch (error) {
    errorMessage.textContent = error.message;
    errorMessage.hidden = false;
  } finally {
    submit.disabled = false;
  }
});

async function initialize() {
  try {
    for (const info of await request()) register(info);
    active ??= sessions.keys().next().value;
    render();
  } catch (error) {
    report(error);
  }
  poll();
}

render();
initialize();

const library = document.querySelector("#library-dialog");
const editor = document.querySelector("#editor");
const collection = document.querySelector("#collection");
const filter = document.querySelector("#library-search");
const registryRows = document.querySelector("#records");
let editCallback;

const palettes = {
  "Default Dark": ["141729", "21b568", "21b568", "343851 f24e50 008463 eca855 08639f c13282 2091f6 e2e3e8 8d91a5 ff7375 3ed7be fdc47d 6ba0c3 ff7dc5 44a7ff ffffff"],
  "Default Light": ["d5dde0", "32364a", "32364a", "141729 f24e50 198c51 ab6918 004878 8f3c91 2091f6 eeeeee 3e4257 ff7375 21b568 fdc47d 1d6da2 ff7dc5 44a7ff ffffff"],
  "Flexoki Dark": ["100f0f", "cecdc3", "cecdc3", "100f0f af3029 66800b ad8301 205ea6 a02f6f 24837b 878580 6f6e69 d14d41 879a39 d0a215 4385be ce5d97 3aa99f cecdc3"],
  "Kanagawa Wave": ["1f1f28", "dcd7ba", "c8c093", "16161d c34043 5d864d c0a36e 7e9cd8 6f549b 6a9589 c8c093 727169 e9585b 98bb6c e6c384 7fb4ca a18bc4 8bc5b9 dcd7ba"],
  "Hacker Blue": ["010515", "11b7ff", "10b6ff", "1e2644 0d7eaf 529cbd 00608a 034765 648593 7ad6ff d1f1ff 2f385a 0fbdff 6fb7d3 43c3f4 5cc0e6 7ab2c7 4dceff fefefe"],
  "Dracula": ["282a36", "f8f8f2", "f8f8f2", "21222c ff5555 50fa7b f1fa8c bd93f9 ff79c6 8be9fd f8f8f2 6272a4 ff6e6e 69ff94 ffffa5 d6acff ff92df a4ffff ffffff"],
  "Nord": ["2e3440", "d8dee9", "d8dee9", "3b4252 bf616a a3be8c ebcb8b 81a1c1 b48ead 88c0d0 e5e9f0 4c566a bf616a a3be8c ebcb8b 81a1c1 b48ead 8fbcbb eceff4"],
  "One Dark": ["282c34", "abb2bf", "528bff", "282c34 e06c75 98c379 e5c07b 61afef c678dd 56b6c2 abb2bf 5c6370 e06c75 98c379 e5c07b 61afef c678dd 56b6c2 ffffff"],
  "Tokyo Night": ["1a1b26", "c0caf5", "c0caf5", "15161e f7768e 9ece6a e0af68 7aa2f7 bb9af7 7dcfff a9b1d6 414868 f7768e 9ece6a e0af68 7aa2f7 bb9af7 7dcfff c0caf5"],
  "Catppuccin Mocha": ["1e1e2e", "cdd6f4", "f5e0dc", "45475a f38ba8 a6e3a1 f9e2af 89b4fa f5c2e7 94e2d5 bac2de 585b70 f38ba8 a6e3a1 f9e2af 89b4fa f5c2e7 94e2d5 a6adc8"],
  "Gruvbox Dark": ["282828", "ebdbb2", "ebdbb2", "282828 cc241d 98971a d79921 458588 b16286 689d6a a89984 928374 fb4934 b8bb26 fabd2f 83a598 d3869b 8ec07c ebdbb2"],
  "Monokai": ["272822", "f8f8f2", "f8f8f0", "272822 f92672 a6e22e f4bf75 66d9ef ae81ff a1efe4 f8f8f2 75715e f92672 a6e22e f4bf75 66d9ef ae81ff a1efe4 f9f8f5"],
  "Solarized Dark": ["002b36", "839496", "93a1a1", "073642 dc322f 859900 b58900 268bd2 d33682 2aa198 eee8d5 002b36 cb4b16 586e75 657b83 839496 6c71c4 93a1a1 fdf6e3"],
  "Solarized Light": ["fdf6e3", "657b83", "586e75", "073642 dc322f 859900 b58900 268bd2 d33682 2aa198 eee8d5 002b36 cb4b16 586e75 657b83 839496 6c71c4 93a1a1 fdf6e3"],
};

const collections = {
  hosts: { title: "Hosts", fields: [
    ["label", "Label"], ["protocol", "Protocol", ["Ssh", "Telnet"]],
    ["address", "Address"], ["port", "Port", "number", 22],
    ["username", "Username"], ["group", "Group"], ["tags", "Tags"],
    ["key_id", "Key", "@keys"], ["identity_id", "Identity", "@identities"],
    ["jump_id", "Jump host", "@hosts"], ["startup_snippet", "Startup snippet", "@snippets"],
    ["term_type", "Terminal type"], ["latin1", "Latin-1", "checkbox"],
    ["skip_close_confirm", "Skip close confirmation", "checkbox"],
  ] },
  identities: { title: "Identities", fields: [
    ["label", "Label"], ["username", "Username"], ["key_id", "Key", "@keys"],
  ] },
  keys: { title: "Keys", fields: [
    ["label", "Label"], ["kind", "Type"], ["public", "Public key", "textarea"],
  ] },
  snippets: { title: "Snippets", fields: [
    ["name", "Name"], ["package", "Package"], ["script", "Script", "textarea"],
  ] },
  rules: { title: "Port forwarding", fields: [
    ["label", "Label"], ["kind", "Type", ["Local", "Remote", "Dynamic"]],
    ["host_id", "SSH host", "@hosts"], ["bind_address", "Bind address", "text", "127.0.0.1"],
    ["bind_port", "Bind port", "number", 8080], ["dest_host", "Destination", "text", "localhost"],
    ["dest_port", "Destination port", "number", 80],
  ] },
  known_hosts: { title: "Known hosts", fields: [
    ["host", "Host"], ["port", "Port", "number", 22], ["key", "Host public key", "textarea"],
  ] },
  logs: { title: "Session logs" },
  settings: { title: "Settings", fields: [
    ["light_ui", "Light interface", "checkbox"], ["font_size", "Terminal font size", "number", 14],
    ["color_scheme", "Terminal palette", Object.keys(palettes)],
    ["cursor", "Cursor shape", ["Block", "Bar", "Underline"]],
    ["cursor_blink", "Blinking cursor", "checkbox"], ["brighten_bold", "Brighten bold colors", "checkbox"],
    ["copy_on_select", "Copy terminal selection", "checkbox"], ["right_click_paste", "Right-click paste", "checkbox"],
    ["term_type", "Terminal type"], ["keepalive_secs", "SSH keepalive interval", "number"],
    ["scrollback", "Scrollback lines", "number"], ["local_shell", "Local shell executable"],
    ["skip_close_confirm", "Skip close confirmation", "checkbox"],
    ["serial.path", "Serial device"], ["serial.baud", "Serial baud rate", "number", 9600],
    ["serial.data_bits", "Serial data bits", ["5", "6", "7", "8"]],
    ["serial.stop_bits", "Serial stop bits", ["1", "2"]],
    ["serial.parity", "Serial parity", ["None", "Even", "Odd"]],
    ["serial.flow", "Serial flow control", ["None", "Hardware", "Software"]],
    ["serial.latin1", "Serial Latin-1", "checkbox"],
  ] },
  imports: { title: "Import" },
};

function recordName(record) {
  return record.label || record.name || record.title || record.address || record.host || record.id;
}

for (const [key, config] of Object.entries(collections)) {
  collection.add(new Option(config.title, key));
}

function showLibraryError(error) {
  const message = document.querySelector("#library-error");
  message.textContent = error.message;
  message.hidden = false;
}

function openEditor(title, fields, values, callback) {
  document.querySelector("#editor-title").textContent = title;
  document.querySelector("#editor-error").hidden = true;
  const fieldset = document.querySelector("#editor-fields");
  fieldset.replaceChildren();
  const read = [];
  for (const [key, labelText, type = "text", fallback] of fields) {
    const label = element("label", labelText);
    const [parent, child] = key.split(".");
    const current = (child ? values[parent]?.[child] : values[key]) ?? fallback ?? "";
    let control;
    if (Array.isArray(type) || type.startsWith("@")) {
      control = element("select");
      if (Array.isArray(type)) {
        for (const option of type) control.add(new Option(option, option));
      } else {
        control.add(new Option("None", ""));
        for (const record of data[type.slice(1)] ?? []) {
          if (record.id !== values.id) control.add(new Option(recordName(record), record.id));
        }
      }
      if (current !== "" || !Array.isArray(type)) control.value = current;
    } else {
      control = element(type === "textarea" ? "textarea" : "input");
      if (type !== "textarea") control.type = type;
      if (type === "checkbox") control.checked = Boolean(current);
      else control.value = current;
      if (type === "number") control.min = "0";
    }
    label.append(control);
    fieldset.append(label);
    read.push(() => [key, type === "checkbox" ? control.checked
      : type === "number" ? Number(control.value)
      : !Array.isArray(type) && type.startsWith("@") && key !== "host_id" ? control.value || null
      : control.value]);
  }
  editCallback = () => {
    const updated = { ...values };
    for (const get of read) {
      const [key, value] = get();
      const [parent, child] = key.split(".");
      if (child) updated[parent] = { ...updated[parent], [child]: /_bits$/.test(child) ? Number(value) : value };
      else updated[key] = value;
    }
    return callback(updated);
  };
  editor.showModal();
}

async function saveLibrary(key, value) {
  data = await api("data/" + key, "POST", JSON.stringify(value));
  renderLibrary();
  applyPreferences();
}

function editRecord(key, record = {}, index = -1) {
  const config = collections[key];
  openEditor(config.title, config.fields, record, async value => {
    if (key === "known_hosts") {
      const hosts = [...data.known_hosts];
      if (index < 0) hosts.push(value);
      else hosts[index] = value;
      await saveLibrary(key, hosts);
    } else {
      await saveLibrary(key, value);
    }
  });
}

function libraryButton(label, action) {
  return button(label, async () => {
    document.querySelector("#library-error").hidden = true;
    try { await action(); } catch (error) { showLibraryError(error); }
  });
}

async function connectFromLibrary(options) {
  const info = await create(options);
  library.close();
  show(info.id);
}

function renderLibrary() {
  if (!data) return;
  const key = collection.value;
  registryRows.replaceChildren();
  document.querySelector("#add-record").hidden = ["imports", "logs", "settings"].includes(key);
  filter.hidden = ["imports", "settings"].includes(key);
  if (key === "imports") {
    const showImported = async (count, label = "hosts") => {
      data = await api("data");
      collection.value = "hosts";
      renderLibrary();
      const message = document.querySelector("#library-error");
      message.textContent = "Imported " + count + " " + label;
      message.hidden = false;
    };
    registryRows.append(libraryButton("Import SSH config", () => {
      openEditor("Import SSH config", [["config", "SSH config contents", "textarea"]], {}, async value => {
        await showImported(await api("import/ssh-config", "POST", value.config));
      });
    }), libraryButton("Import PuTTY sessions", async () => {
      await showImported(await api("import/putty", "POST"));
    }), libraryButton("Import Termius data", () => {
      openEditor("Import Termius data", [
        ["path", "Termius JSON or IndexedDB path (blank uses the installed app’s folder)"],
        ["include_secrets", "Import passwords and private keys", "checkbox"],
      ], {}, async value => {
        await showImported(await api("import/termius", "POST", JSON.stringify(value)), "records");
      });
    }));
    return;
  }
  if (key === "settings") {
    registryRows.append(libraryButton("Edit settings", () => editRecord(key, data.settings)));
    return;
  }
  const records = data[key] ?? [];
  if (key === "keys") {
    registryRows.append(libraryButton("Generate SSH key", () => {
      openEditor("Generate SSH key", [["label", "Label"], ["algorithm", "Algorithm", ["Ed25519", "RSA"]]], {}, async value => {
        data = await api("keys/generate", "POST", JSON.stringify(value));
        renderLibrary();
      });
    }));
  }
  const search = filter.value.trim().toLowerCase();
  records.forEach((record, index) => {
    const name = recordName(record) ?? "Untitled";
    const details = [record.group, record.address, record.tags, record.started, record.result].filter(Boolean).join(" · ");
    if (!(name + " " + details).toLowerCase().includes(search)) return;
    const row = element("div", "", "record");
    const description = element("div");
    description.append(element("strong", name));
    if (details) description.append(element("small", details));
    row.append(description);
    if (key === "hosts") {
      row.append(libraryButton("Connect", () => connectFromLibrary({ host_id: record.id })));
      if (record.protocol === "Ssh") {
        row.append(libraryButton("SFTP", () => {
          library.close();
          openFiles({ host: record.id }, name);
        }));
        row.append(libraryButton("Verify keys", async () => {
          const port = record.port || 22;
          const keys = await api("host-keys/scan", "POST", JSON.stringify({ address: record.address, port }));
          const fingerprints = keys.map(key => key.key.split(" ")[0] + " " + key.fingerprint).join("\n");
          if (!confirm("Verify these fingerprints with the SSH server administrator before trusting them.\n\n"
            + fingerprints + "\n\nReplace saved keys for this host?")) return;
          const previous = data.known_hosts.filter(key => key.host !== keys[0].host || key.port !== port);
          await saveLibrary("known_hosts", previous.concat(keys.map(({ host, port, key }) => ({ host, port, key }))));
        }));
      }
    } else if (key === "rules") {
      row.append(libraryButton("Start", () => connectFromLibrary({ rule_id: record.id })));
    } else if (key === "snippets") {
      row.append(libraryButton("Run in active session", async () => {
        if (!active) throw new Error("Open a session first");
        const session = sessions.get(active);
        const enter = session.screen ? "\r" : "\n";
        const command = record.script.replaceAll("\r\n", "\n").replaceAll("\n", enter);
        await session.write(command + enter);
        library.close();
      }));
    } else if (key === "keys") {
      row.append(libraryButton("Import private key", () => {
        openEditor("Import private key", [["pem", "Private key", "textarea"]], {}, async value => {
          await api("key/" + encodeURIComponent(record.id), "POST", value.pem);
        });
      }));
    }
    if (["hosts", "identities", "keys"].includes(key)) {
      const label = key === "keys" ? "Passphrase" : "Password";
      row.append(libraryButton(label, () => {
        openEditor("Save " + label.toLowerCase(), [["secret", label + " (blank removes the saved value)", "password"]], {}, async value => {
          if (!value.secret && !confirm("Remove the saved " + label.toLowerCase() + "?")) throw new Error("Saved value kept");
          await api("credential/" + encodeURIComponent(record.id), "POST", value.secret);
        });
      }));
    }
    if (key !== "logs") row.append(libraryButton("Edit", () => editRecord(key, record, index)));
    row.append(libraryButton("Delete", async () => {
      if (!confirm("Delete " + name + "?")) return;
      if (key === "known_hosts") await saveLibrary(key, records.filter((_, n) => n !== index));
      else {
        data = await api("data/" + key + "/" + encodeURIComponent(record.id), "DELETE");
        renderLibrary();
      }
    }));
    registryRows.append(row);
  });
  if (!registryRows.childElementCount) registryRows.append(element("p", "No records"));
}


function updateTerminalOptions(terminal) {
  const settings = data?.settings ?? {};
  const palette = palettes[settings.color_scheme] ?? palettes["Default Dark"];
  const keys = ["background", "foreground", "cursor", "black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
    "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];
  const colors = [...palette.slice(0, 3), ...palette[3].split(" ")];
  terminal.options = {
    fontSize: Math.max(10, Math.min(32, settings.font_size || 14)),
    cursorStyle: settings.cursor?.toLowerCase() ?? "block",
    cursorBlink: (settings.cursor_blink ?? true) && !matchMedia("(prefers-reduced-motion: reduce)").matches,
    drawBoldTextInBrightColors: settings.brighten_bold ?? true,
    scrollback: Math.min(settings.scrollback ?? 40000, 100000),
    theme: Object.fromEntries(keys.map((key, index) => [key, "#" + colors[index]])),
  };
}

function applyPreferences() {
  const root = document.documentElement;
  const settings = data.settings;
  root.classList.toggle("light", settings.light_ui);
  for (const session of sessions.values()) {
    if (!session.screen) continue;
    updateTerminalOptions(session.screen);
    if (session.mounted && session.output.clientWidth) session.fit.fit();
  }
}

document.querySelector("#library").addEventListener("click", async () => {
  library.showModal();
  registryRows.replaceChildren(element("p", "Loading…"));
  try {
    data = await api("data");
    applyPreferences();
    renderLibrary();
  } catch (error) {
    showLibraryError(error);
  }
});
document.querySelector("#add-record").addEventListener("click", () => {
  if (data) editRecord(collection.value);
});
document.querySelector("#cancel-edit").addEventListener("click", () => editor.close());
collection.addEventListener("change", () => { filter.value = ""; renderLibrary(); });
filter.addEventListener("input", renderLibrary);
document.querySelector("#edit-record").addEventListener("submit", async event => {
  event.preventDefault();
  const submit = event.currentTarget.querySelector("[type=submit]");
  submit.disabled = true;
  try {
    await editCallback();
    editor.close();
  } catch (error) {
    const message = document.querySelector("#editor-error");
    message.textContent = error.message;
    message.hidden = false;
  } finally {
    submit.disabled = false;
  }
});
editor.addEventListener("close", () => document.querySelector("#editor-fields").replaceChildren());
api("data").then(snapshot => { data = snapshot; applyPreferences(); }).catch(report);
