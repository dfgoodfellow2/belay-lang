// Belay for VS Code — check-on-save diagnostics.
//
// v1 consumes the stable-code-as-API surface: `belay check` writes its
// structured diagnostics ({id, code, line, col, message, hints}) as one JSON
// line to stderr and prints per-file summaries to stdout. This extension
// spawns the CLI, maps the payload onto VS Code's Diagnostic[] (code = the
// stable E-code, hints = related information), and publishes it. There is no
// LSP server yet — the diagnostics-via-CLI pattern is the v1; the LSP is
// Tier 4 (see editors/README.md and the root README's surface table).
"use strict";

const vscode = require("vscode");
const { spawn } = require("child_process");
const path = require("path");

const DIAG_SOURCE = "belay";

/** The diagnostic collection this extension owns. */
let collection = null;

/** Guards a one-time "belay binary not found" message per session. */
let missingBinaryAnnounced = false;

function activate(context) {
  collection = vscode.languages.createDiagnosticCollection(DIAG_SOURCE);

  context.subscriptions.push(
    collection,
    vscode.workspace.onDidOpenTextDocument((doc) => checkDocument(doc)),
    vscode.workspace.onDidSaveTextDocument((doc) => checkDocument(doc)),
    vscode.commands.registerCommand("belay.check", () => {
      const editor = vscode.window.activeTextEditor;
      if (editor) {
        checkDocument(editor.document, { force: true });
      }
    }),
    vscode.workspace.onDidCloseTextDocument((doc) => {
      if (doc) {
        collection.delete(doc.uri);
      }
    })
  );

  // A window restored from a previous session has open documents but no
  // open/save events yet; give them the same treatment.
  for (const doc of vscode.workspace.textDocuments) {
    checkDocument(doc);
  }
}

function deactivate() {
  collection = null;
}

function isBelayDocument(doc) {
  return Boolean(doc && doc.languageId === "belay");
}

function checkDocument(doc, opts) {
  if (!isBelayDocument(doc)) {
    return;
  }
  const force = Boolean(opts && opts.force);
  const config = vscode.workspace.getConfiguration("belay", doc.uri);
  if (!force && !config.get("checkOnSave", true)) {
    return;
  }

  const executable = config.get("executablePath", "belay") || "belay";
  const world = config.get("world", "demo") || "demo";

  const args = ["check", "--world", world];
  // An untitled buffer is not on disk yet, so it goes through the stdin door
  // (`belay check` with no source arguments reads stdin).
  let stdinText = null;
  if (!doc.isUntitled) {
    args.push(doc.fileName);
  } else {
    stdinText = doc.getText();
  }

  let child;
  try {
    child = spawn(executable, args, {
      cwd: workspaceRootFor(doc),
      windowsHide: true,
    });
  } catch (err) {
    reportMissingBinary(executable);
    return;
  }

  child.stdin.on("error", () => {
    // EPIPE when the tool exits before reading stdin is harmless.
  });
  child.stdin.end(stdinText !== null ? stdinText : undefined);

  let stdout = "";
  let stderr = "";
  child.stdout.on("data", (d) => (stdout += d));
  child.stderr.on("data", (d) => (stderr += d));

  child.on("error", (err) => {
    if (err && (err.code === "ENOENT" || err.code === "EACCES")) {
      reportMissingBinary(executable);
    }
  });

  child.on("close", (code) => {
    const payload = parseDiagnostics(stderr);
    if (payload === null) {
      // No structured payload. A failing check that said nothing structured
      // still deserves a marker; a clean exit (or pure tool chatter, such as
      // the startup notice) clears the file.
      const fallback =
        code !== 0 && stderr.trim() ? [genericDiagnostic(stderr, doc)] : [];
      collection.set(doc.uri, fallback);
      return;
    }
    collection.set(doc.uri, payload.map((d) => toDiagnostic(d, doc)));
  });
}

// parseDiagnostics extracts the {id, code, line, col, message, hints} payload
// from the CLI's stderr. In the common case stderr IS the payload: one JSON
// array (belayer.List) or one JSON object (a single error). Other writers —
// the startup notice, shell wrappers — may precede it, so fall back to
// scanning for the first line that parses into a diagnostics-shaped value.
// Returns null when nothing structured was found.
function parseDiagnostics(raw) {
  const text = String(raw || "").trim();
  if (!text) {
    return null;
  }
  const whole = normalizePayload(tryParse(text));
  if (whole !== null) {
    return whole;
  }
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!(trimmed.startsWith("[") || trimmed.startsWith("{"))) {
      continue;
    }
    const parsed = normalizePayload(tryParse(trimmed));
    if (parsed !== null) {
      return parsed;
    }
  }
  return null;
}

function tryParse(text) {
  try {
    return JSON.parse(text);
  } catch (_) {
    return null;
  }
}

function normalizePayload(value) {
  if (Array.isArray(value)) {
    const diags = value.filter(
      (d) => d && typeof d === "object" && typeof d.code === "string"
    );
    return diags.length > 0 ? diags : null;
  }
  if (value && typeof value === "object" && typeof value.code === "string") {
    return [value];
  }
  return null;
}

function toDiagnostic(d, doc) {
  // line/col are 1-based in the diagnostics surface.
  const line = Math.max(0, Number(d.line || 1) - 1);
  const col = Math.max(0, Number(d.col || 1) - 1);
  const range = new vscode.Range(line, col, line, col);

  const diagnostic = new vscode.Diagnostic(
    range,
    String(d.message || d.code || "check failed"),
    severityFor(d.code)
  );
  diagnostic.source = DIAG_SOURCE;
  diagnostic.code = String(d.code); // the stable E-code

  const hints = Array.isArray(d.hints) ? d.hints : [];
  const related = hints
    .filter((h) => typeof h === "string" && h.length > 0)
    .map((h) => {
      const location = new vscode.Location(doc.uri, range);
      return new vscode.DiagnosticRelatedInformation(location, "hint: " + h);
    });
  if (related.length > 0) {
    diagnostic.relatedInformation = related;
  }
  return diagnostic;
}

// Holes are incomplete, not wrong: a `...` states what the compiler expects.
// Everything else the check gate rejects is an error.
function severityFor(code) {
  return code === "E_HOLE"
    ? vscode.DiagnosticSeverity.Warning
    : vscode.DiagnosticSeverity.Error;
}

function genericDiagnostic(raw, doc) {
  const firstLine = String(raw).trim().split("\n")[0].slice(0, 300);
  const diagnostic = new vscode.Diagnostic(
    new vscode.Range(0, 0, 0, 0),
    "belay check failed without structured diagnostics: " + firstLine,
    vscode.DiagnosticSeverity.Error
  );
  diagnostic.source = DIAG_SOURCE;
  return diagnostic;
}

function workspaceRootFor(doc) {
  const folder = vscode.workspace.getWorkspaceFolder(doc.uri);
  if (folder) {
    return folder.uri.fsPath;
  }
  if (doc.isUntitled) {
    const first = vscode.workspace.workspaceFolders;
    return first && first.length > 0 ? first[0].uri.fsPath : undefined;
  }
  return path.dirname(doc.fileName);
}

function reportMissingBinary(executable) {
  if (missingBinaryAnnounced) {
    return;
  }
  missingBinaryAnnounced = true;
  vscode.window.showErrorMessage(
    `Belay: the belay binary (${executable}) was not found on PATH. ` +
      "Install the toolchain, or point `belay.executablePath` at it. " +
      "Syntax highlighting works without it; diagnostics need the binary."
  );
}

module.exports = {
  activate,
  deactivate,
};
