"use strict";

const $ = (id) => document.getElementById(id);
const backend = window.go.main.App;
let network = {};
let speakerIP = "";
let resumable = false; // the speaker has joined; only the last steps failed

function show(id) {
  for (const s of document.querySelectorAll("section")) s.hidden = s.id !== id;
  const first = $(id).querySelector("input:not([type=radio]):not([type=checkbox]), button.primary");
  if (first) first.focus();
}

document.querySelectorAll("[data-go]").forEach((b) => {
  b.addEventListener("click", () => (b.dataset.go === "network" ? checkNetwork() : show(b.dataset.go)));
});

// --- network check

const networkMessages = {
  ok: ["good", (n) => `Connected in ${n.phyMode} mode, channel ${n.channel}. This will work.`],
  blocked: ["bad", (n) => `Connected in ${n.phyMode} mode, channel ${n.channel}. The speaker cannot hear Wi-Fi 6 or newer. ` +
    "Turn Wi-Fi 6 (802.11ax) off for this band in the router settings, or connect to a band without it, then check again. " +
    "You can turn it back on after setup."],
  offline: ["bad", () => "This computer is not connected to Wi-Fi. An Ethernet connection is not enough."],
  unknown: ["warn", () => "The Wi-Fi mode cannot be checked on this system. Make sure Wi-Fi 6 (802.11ax) is off in the router " +
    "settings for the band this computer uses, and choose the Wi-Fi connection below."],
};

async function checkNetwork() {
  show("network");
  const status = $("network-status");
  status.className = "note";
  status.textContent = "Checking…";
  $("address-field").hidden = true;
  $("recheck").disabled = $("network-next").disabled = true;
  network = await backend.CheckNetwork();
  const [kind, text] = networkMessages[network.status];
  status.className = `note ${kind}`;
  status.textContent = text(network);
  const addresses = network.addresses || [];
  $("address").replaceChildren(...addresses.map((a) => new Option(`${a.interface} (${a.ip})`, a.ip)));
  $("saved").replaceChildren(...(network.saved || []).map((name) => Object.assign(document.createElement("option"), { value: name })));
  $("address-field").hidden = addresses.length === 0;
  $("recheck").disabled = false;
  $("network-next").disabled = network.status === "offline" || (network.status === "unknown" && !addresses.length);
  $("network-next").textContent = network.status === "blocked" ? "Continue anyway" : "Continue";
}
$("recheck").addEventListener("click", checkNetwork);
$("network-next").addEventListener("click", () => show("reset"));

// --- network name and password

const wired = () => document.querySelector("[name=link]:checked").value === "wired";
document.querySelectorAll("[name=link]").forEach((r) => {
  r.addEventListener("change", () => { $("wifi-fields").hidden = wired(); });
});
$("reveal").addEventListener("change", (e) => { $("password").type = e.target.checked ? "text" : "password"; });
$("form").addEventListener("submit", (e) => { e.preventDefault(); connect(); });

function connect() {
  $("form-error").hidden = true;
  if (!wired() && !$("ssid").value) {
    showFormError("Enter the network name.");
    return;
  }
  run(() => backend.Setup({
    ip: network.ip || $("address").value,
    ssid: $("ssid").value,
    password: $("password").value,
    wired: wired(),
    name: $("speaker-name").value.trim(),
  }), "sending");
}

function showFormError(text) {
  show("credentials");
  $("form-error").textContent = text;
  $("form-error").hidden = false;
}

// --- progress

const order = ["sending", "finishing", "restarting"];

function setStep(step) {
  const at = order.indexOf(step);
  for (const li of document.querySelectorAll("#steps li")) {
    const i = order.indexOf(li.dataset.step);
    li.className = i < at ? "complete" : i === at ? "active" : "";
  }
  if (step !== "sending") $("remaining").textContent = "";
}

window.runtime.EventsOn("progress", (step, seconds) => {
  if (step === "sending") $("remaining").textContent = `up to ${seconds} s`;
  else if (step === "listening") $("remaining").textContent = "waiting for an answer";
  else setStep(step);
});

async function run(operation, firstStep) {
  $("remaining").textContent = "";
  $("stop").disabled = false;
  setStep(firstStep);
  show("progress");
  finish(await operation());
}
$("stop").addEventListener("click", () => { $("stop").disabled = true; backend.Cancel(); });

// --- results

const failures = {
  "no-answer": ["The speaker did not answer", [
    "Blinking blue: the speaker did not hear this computer. Check that Wi-Fi 6 (802.11ax) is off for the band this computer uses.",
    "Blinking yellow or orange: it has the settings but cannot join. Check the network name and password, put it in setup mode again and retry.",
    "Solid light: unplug it, plug it in again and wait a minute. It may already be connected.",
  ]],
  "cannot-send": ["This computer cannot reach the network", [
    "On a Mac, open System Settings > Privacy & Security > Local Network and allow Sonica Setup.",
    "On Windows, allow Sonica Setup in the firewall for private networks.",
  ]],
  unfinished: ["The speaker joined, but setup is not finished", [
    "Unplug the speaker, plug it in again, wait a minute, then try again.",
    "If the system asked whether to accept incoming connections, allow it.",
  ]],
  error: ["Setup failed", ["Close other copies of this program and try again."]],
};

function finish(result) {
  if (result.code === "ok") {
    $("password").value = "";
    speakerIP = result.ip;
    $("done-name").textContent = result.name;
    $("new-name").value = $("speaker-name").value.trim();
    $("rename-form").hidden = !result.renameFailed;
    $("done-ip").textContent = result.ip;
    $("done-warning").hidden = !result.warning;
    $("done-warning").textContent = "The speaker works but could not be restarted. Unplug it and plug it in again, " +
      "otherwise it may drop off the network.";
    $("done-status").textContent = result.renameFailed ? "The speaker kept its old name. You can try to rename it again."
      : result.rang ? "The speaker has just played a sound so that you can tell which one it is." : "";
    show("done");
    return;
  }
  if (result.code === "invalid") return showFormError(sentence(result.message));
  if (result.code === "canceled" && !result.ip) return show("credentials");
  resumable = Boolean(result.ip);
  speakerIP = result.ip;
  const [title, advice] = failures[resumable ? "unfinished" : result.code] || failures.error;
  $("failed-title").textContent = title;
  const list = document.createElement("ul");
  for (const text of advice) list.append(Object.assign(document.createElement("li"), { textContent: text }));
  $("failed-advice").replaceChildren(list);
  $("failed-detail").textContent = result.code === "canceled" ? "" : `Details: ${result.message}`;
  show("failed");
}
$("retry").addEventListener("click", () => {
  if (resumable) run(() => backend.Resume(speakerIP, $("speaker-name").value), "finishing");
  else connect();
});

const sentence = (s) => s.charAt(0).toUpperCase() + s.slice(1) + (s.endsWith(".") ? "" : ".");

async function onSpeaker(busy, operation) {
  const buttons = document.querySelectorAll("#done button");
  buttons.forEach((b) => { b.disabled = true; });
  $("done-status").textContent = busy;
  try {
    $("done-status").textContent = await operation();
  } catch (err) {
    $("done-status").textContent = sentence(String(err));
  }
  buttons.forEach((b) => { b.disabled = false; });
}
$("ring").addEventListener("click", () => onSpeaker("Sending…", async () => {
  await backend.Ring(speakerIP);
  return "The speaker should have played a sound.";
}));
$("rename-form").addEventListener("submit", (e) => {
  e.preventDefault();
  onSpeaker("Renaming…", async () => {
    $("done-name").textContent = await backend.Rename(speakerIP, $("new-name").value);
    $("rename-form").hidden = true;
    return "Renamed.";
  });
});
document.querySelectorAll(".quit").forEach((b) => b.addEventListener("click", () => window.runtime.Quit()));

checkNetwork();
