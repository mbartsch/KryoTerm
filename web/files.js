const fileDialog = document.querySelector("#files-dialog");
const remoteFiles = document.querySelector("#remote-files");
const remotePath = document.querySelector("#remote-path");
const fileStatus = document.querySelector("#file-status");
const filePicker = document.querySelector("#file-picker");
let fileTarget;
let directory = ".";
let fileGeneration = 0;

function filePath(name) {
  return directory.replace(/\/$/, "") + "/" + name;
}

function remoteURL(action, path, extra = {}) {
  return "/api/files/" + action + "?" + new URLSearchParams({ ...fileTarget, path, ...extra });
}

async function fileRequest(action, path, extra, body) {
  const response = await fetch(remoteURL(action, path, extra), {
    method: action === "list" || action === "download" ? "GET" : "POST",
    body, headers: { "X-KryoTerm": "workspace" },
  });
  if (!response.ok) throw new Error((await response.text()).trim());
  return response;
}

function fileAction(label, operation) {
  return button(label, async () => {
    try { await operation(); } catch (error) { fileStatus.textContent = error.message; }
  });
}

async function browse(path) {
  const generation = ++fileGeneration;
  fileStatus.textContent = "Loading…";
  remoteFiles.replaceChildren();
  try {
    const listing = await (await fileRequest("list", path)).json();
    if (generation !== fileGeneration) return;
    directory = listing.path;
    remotePath.value = directory;
    fileStatus.textContent = "";
    for (const entry of listing.entries ?? []) {
      const name = entry.name ?? entry.Name;
      if (!name || name === "." || name === ".." || name.includes("/")) continue;
      const isDirectory = entry.is_dir ?? entry.IsDir ?? entry.Directory ?? false;
      const row = element("div", "", "record");
      const description = element("div");
      description.append(element("strong", name),
        element("small", isDirectory ? "Folder" : (entry.size ?? entry.Size ?? 0) + " bytes"));
      row.append(description);
      if (isDirectory) {
        row.append(fileAction("Open", () => browse(filePath(name))));
      } else {
        row.append(fileAction("Download", async () => {
          fileStatus.textContent = "Downloading " + name + "…";
          const response = await fileRequest("download", filePath(name));
          const url = URL.createObjectURL(await response.blob());
          const download = element("a");
          download.href = url;
          download.download = name;
          download.click();
          setTimeout(() => URL.revokeObjectURL(url), 1000);
          fileStatus.textContent = "Downloaded " + name;
        }));
      }
      row.append(
        fileAction("Rename", async () => {
          const next = prompt("New name", name);
          if (!next || next === name) return;
          validateFilename(next);
          await fileRequest("rename", filePath(name), { to: filePath(next) });
          await browse(directory);
        }),
        fileAction("Delete", async () => {
          if (!confirm("Delete " + name + " from the remote host?")) return;
          await fileRequest("remove", filePath(name), { directory: isDirectory });
          await browse(directory);
        }),
      );
      remoteFiles.append(row);
    }
    if (!remoteFiles.childElementCount) remoteFiles.append(element("p", "Empty folder"));
  } catch (error) {
    if (generation === fileGeneration) fileStatus.textContent = error.message;
  }
}

function validateFilename(name) {
  if (!name || name === "." || name === ".." || /[/\0]/.test(name)) {
    throw new Error("Enter a single file or folder name");
  }
}

function openFiles(target, title) {
  fileTarget = target;
  document.querySelector("#files-title").textContent = "SFTP · " + title;
  remotePath.value = ".";
  fileDialog.showModal();
  browse(".");
}

document.querySelector("#browse-files").addEventListener("submit", event => {
  event.preventDefault();
  browse(remotePath.value);
});
document.querySelector("#parent-directory").addEventListener("click", () => browse(filePath("..")));
document.querySelector("#upload-file").addEventListener("click", () => filePicker.click());
filePicker.addEventListener("change", async () => {
  const file = filePicker.files[0];
  if (!file) return;
  try {
    validateFilename(file.name);
    if (!confirm("Upload " + file.name + " to " + directory + "? An existing file with the same name will be replaced.")) return;
    fileStatus.textContent = "Uploading " + file.name + "…";
    await fileRequest("upload", filePath(file.name), {}, file);
    await browse(directory);
  } catch (error) {
    fileStatus.textContent = error.message;
  } finally {
    filePicker.value = "";
  }
});
document.querySelector("#new-folder").addEventListener("click", async () => {
  const name = prompt("Folder name");
  if (!name) return;
  try {
    validateFilename(name);
    await fileRequest("mkdir", filePath(name));
    await browse(directory);
  } catch (error) {
    fileStatus.textContent = error.message;
  }
});
fileDialog.addEventListener("close", () => fileGeneration++);
