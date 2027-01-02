import { redo, undo } from "@codemirror/commands";
import { EditorSelection, Prec, type EditorState, type Extension, type Text } from "@codemirror/state";
import { EditorView } from "@codemirror/view";

export type VimMode = "normal" | "insert" | "visual" | "visual line";
export type PromptKind = ":" | "/" | "?";

interface Hooks {
  mode: (mode: VimMode) => void;
  prompt: (kind: PromptKind) => void;
  close: () => void;
  notice: (text: string) => void;
}

type Operator = "d" | "y" | "c";
type FindDir = "f" | "F" | "t" | "T";
type Motion = { pos: number; raw?: number; inclusive?: boolean; linewise?: boolean };

const WORD = /[\p{L}\p{N}_]/u;
const SPACE = /\s/;

const clampDoc = (doc: Text, pos: number): number => {
  const p = Math.max(0, Math.min(doc.length, pos));
  const line = doc.lineAt(p);
  return line.length === 0 ? line.from : Math.min(p, line.to - 1);
};
const clampNormal = (state: EditorState, pos: number): number => clampDoc(state.doc, pos);
const charAt = (doc: Text, pos: number): string => doc.sliceString(pos, pos + 1);
const firstNonBlank = (doc: Text, line: number): number => {
  const l = doc.line(line);
  const offset = l.text.search(/\S/);
  return l.from + (offset < 0 ? 0 : offset);
};

const wordForward = (doc: Text, start: number, count: number, big: boolean): number => {
  let p = clampDoc(doc, start);
  const word = (ch: string) => (big ? !SPACE.test(ch) : WORD.test(ch));
  for (let n = 0; n < count; n++) {
    while (p < doc.length && word(charAt(doc, p))) p++;
    while (p < doc.length && !SPACE.test(charAt(doc, p))) p++;
    while (p < doc.length && SPACE.test(charAt(doc, p))) p++;
  }
  return p;
};

const wordBackward = (doc: Text, start: number, count: number, big: boolean): number => {
  let p = start;
  const word = (ch: string) => (big ? !SPACE.test(ch) : WORD.test(ch));
  for (let n = 0; n < count; n++) {
    while (p > 0 && SPACE.test(charAt(doc, p - 1))) p--;
    if (p > 0 && word(charAt(doc, p - 1))) while (p > 0 && word(charAt(doc, p - 1))) p--;
    else while (p > 0 && !SPACE.test(charAt(doc, p - 1)) && !word(charAt(doc, p - 1))) p--;
  }
  return p;
};

const wordEnd = (doc: Text, start: number, count: number, big: boolean): number => {
  let p = start;
  const word = (ch: string) => (big ? !SPACE.test(ch) : WORD.test(ch));
  for (let n = 0; n < count; n++) {
    if (p < doc.length - 1) p++;
    while (p < doc.length && SPACE.test(charAt(doc, p))) p++;
    if (p >= doc.length) return Math.max(0, doc.length - 1);
    if (word(charAt(doc, p))) while (p + 1 < doc.length && word(charAt(doc, p + 1))) p++;
    else while (p + 1 < doc.length && !SPACE.test(charAt(doc, p + 1)) && !word(charAt(doc, p + 1))) p++;
  }
  return p;
};

export class Vim {
  readonly extension: Extension;
  private mode: VimMode = "normal";
  private digits = "";
  private outerCount = 1;
  private explicitCount = false;
  private op: Operator | null = null;
  private gPrefix = false;
  private awaitChar: { kind: "find"; dir: FindDir } | { kind: "replace" } | null = null;
  private register = "";
  private registerLinewise = false;
  private lastFind: { dir: FindDir; char: string } | null = null;
  private lastSearch = "";
  private visualStart = 0;
  private visualEnd = 0;
  private goal: number | null = null;
  private activeView: EditorView | null = null;

  constructor(private hooks: Hooks) {
    this.extension = Prec.highest(EditorView.domEventHandlers({ keydown: (event, view) => this.onKey(event, view) }));
  }

  attach(view: EditorView): () => void {
    this.activeView = view;
    return () => {
      if (this.activeView === view) this.activeView = null;
    };
  }

  submit(kind: PromptKind, input: string): void {
    if (kind === ":") this.exCommand(input.trim());
    else this.search(input.trim(), kind === "?", false);
  }

  private onKey(event: KeyboardEvent, view: EditorView): boolean {
    if (event.isComposing) return false;
    let key = event.key;
    if (event.ctrlKey || event.metaKey || event.altKey) {
      if (event.ctrlKey && !event.metaKey && !event.altKey && this.mode !== "insert") {
        if (key === "r") {
          event.preventDefault();
          redo(view);
          return true;
        }
        if (key === "c" || key === "[") {
          event.preventDefault();
          this.escape(view);
          return true;
        }
      }
      return false;
    }
    if (this.mode === "insert") {
      if (key === "Escape") {
        event.preventDefault();
        this.exitInsert(view);
        return true;
      }
      return false;
    }
    event.preventDefault();
    if (key === "Escape") {
      this.escape(view);
      return true;
    }
    if (key === "ArrowLeft") key = "h";
    else if (key === "ArrowRight") key = "l";
    else if (key === "ArrowUp") key = "k";
    else if (key === "ArrowDown") key = "j";
    else if (key === "Backspace") key = "h";

    if (this.awaitChar) {
      this.finishChar(view, key);
      return true;
    }
    if (this.gPrefix) {
      this.gPrefix = false;
      if (key === "g") this.runMotion(view, "gg");
      else this.resetPending();
      return true;
    }
    if (/^[0-9]$/.test(key) && (key !== "0" || this.digits !== "")) {
      this.digits += key;
      return true;
    }
    if (this.mode.startsWith("visual")) this.visualKey(view, key);
    else this.normalKey(view, key);
    return true;
  }

  private setMode(mode: VimMode): void {
    if (this.mode === mode) return;
    this.mode = mode;
    this.hooks.mode(mode);
  }

  private resetPending(): void {
    this.digits = "";
    this.outerCount = 1;
    this.explicitCount = false;
    this.op = null;
    this.gPrefix = false;
    this.awaitChar = null;
    this.goal = null;
  }

  private takeCount(): number {
    const n = this.digits ? parseInt(this.digits, 10) : 1;
    this.digits = "";
    return Number.isFinite(n) && n > 0 ? n : 1;
  }

  private cursor(view: EditorView, pos: number): void {
    view.dispatch({ selection: EditorSelection.cursor(clampNormal(view.state, pos)), scrollIntoView: true });
    this.goal = null;
  }

  private escape(view: EditorView): void {
    const wasVisual = this.mode.startsWith("visual");
    const visualEnd = this.visualEnd;
    this.resetPending();
    if (wasVisual) {
      this.setMode("normal");
      this.cursor(view, visualEnd);
    } else {
      this.setMode("normal");
    }
  }

  private exitInsert(view: EditorView): void {
    const head = view.state.selection.main.head;
    const line = view.state.doc.lineAt(head);
    this.setMode("normal");
    this.cursor(view, head > line.from ? head - 1 : head);
    this.resetPending();
  }

  private enterInsert(view: EditorView, at: number): void {
    view.dispatch({ selection: EditorSelection.cursor(Math.max(0, Math.min(view.state.doc.length, at))), scrollIntoView: true });
    this.setMode("insert");
    this.resetPending();
  }

  private normalKey(view: EditorView, key: string): void {
    if (this.op) {
      if (key === this.op) {
        const n = Math.max(1, this.outerCount * this.takeCount());
        const line = view.state.doc.lineAt(clampNormal(view.state, view.state.selection.main.head));
        this.applyLines(view, this.op, line.number, Math.min(view.state.doc.lines, line.number + n - 1));
        this.resetPending();
        return;
      }
      if (key === "f" || key === "F" || key === "t" || key === "T") {
        this.awaitChar = { kind: "find", dir: key };
        return;
      }
      if (key === "g") {
        this.gPrefix = true;
        return;
      }
      this.runMotion(view, key);
      return;
    }

    if (key === "d" || key === "y" || key === "c") {
      this.op = key;
      this.outerCount = this.takeCount();
      return;
    }
    if (key === "g") {
      this.gPrefix = true;
      return;
    }
    if (key === "f" || key === "F" || key === "t" || key === "T") {
      this.awaitChar = { kind: "find", dir: key };
      return;
    }
    if (key === "r") {
      this.awaitChar = { kind: "replace" };
      return;
    }
    if (key === ":" || key === "/" || key === "?") {
      this.resetPending();
      this.hooks.prompt(key);
      return;
    }

    const doc = view.state.doc;
    const current = clampNormal(view.state, view.state.selection.main.head);
    const line = doc.lineAt(current);

    switch (key) {
      case "i": this.enterInsert(view, current); return;
      case "a": this.enterInsert(view, current < line.to ? current + 1 : line.to); return;
      case "I": this.enterInsert(view, firstNonBlank(doc, line.number)); return;
      case "A": this.enterInsert(view, line.to); return;
      case "o": {
        view.dispatch({ changes: { from: line.to, insert: "\n" }, selection: EditorSelection.cursor(line.to + 1) });
        this.setMode("insert");
        this.resetPending();
        return;
      }
      case "O": {
        view.dispatch({ changes: { from: line.from, insert: "\n" }, selection: EditorSelection.cursor(line.from) });
        this.setMode("insert");
        this.resetPending();
        return;
      }
      case "v": this.enterVisual(view, false); return;
      case "V": this.enterVisual(view, true); return;
      case "x": {
        const n = this.takeCount();
        this.applyRange(view, "d", current, Math.min(line.to, current + n), false);
        this.resetPending();
        return;
      }
      case "X": {
        const n = this.takeCount();
        this.applyRange(view, "d", Math.max(line.from, current - n), current, false);
        this.resetPending();
        return;
      }
      case "D":
        this.applyRange(view, "d", current, line.to, false);
        this.resetPending();
        return;
      case "C":
        this.applyRange(view, "c", current, line.to, false);
        this.resetPending();
        return;
      case "Y": {
        const n = this.takeCount();
        this.applyLines(view, "y", line.number, Math.min(doc.lines, line.number + n - 1));
        this.resetPending();
        return;
      }
      case "s": {
        const n = this.takeCount();
        this.applyRange(view, "c", current, Math.min(line.to, current + n), false);
        this.resetPending();
        return;
      }
      case "S": {
        const n = this.takeCount();
        this.applyLines(view, "c", line.number, Math.min(doc.lines, line.number + n - 1));
        this.resetPending();
        return;
      }
      case "J": {
        const n = Math.max(2, this.takeCount());
        for (let i = 1; i < n; i++) {
          const l = view.state.doc.lineAt(clampNormal(view.state, view.state.selection.main.head));
          if (l.number >= view.state.doc.lines) break;
          const next = view.state.doc.line(l.number + 1);
          const indent = next.text.search(/\S/);
          const to = indent < 0 ? next.to : next.from + indent;
          view.dispatch({ changes: { from: l.to, to, insert: " " } });
        }
        this.cursor(view, current);
        this.resetPending();
        return;
      }
      case "u": undo(view); this.resetPending(); return;
      case "p":
      case "P": {
        const n = this.takeCount();
        this.paste(view, key === "p", n);
        this.resetPending();
        return;
      }
      case "~": {
        const n = this.takeCount();
        const to = Math.min(line.to, current + n);
        const flipped = doc.sliceString(current, to).replace(/./gu, (c) => (c === c.toUpperCase() ? c.toLowerCase() : c.toUpperCase()));
        view.dispatch({ changes: { from: current, to, insert: flipped } });
        this.cursor(view, current + Math.max(0, n - 1));
        this.resetPending();
        return;
      }
      case "n": this.search(this.lastSearch, false, true); this.resetPending(); return;
      case "N": this.search(this.lastSearch, true, true); this.resetPending(); return;
      case ";": if (this.lastFind) this.runFind(view, this.lastFind.dir, this.lastFind.char); else this.resetPending(); return;
      case ",": {
        if (!this.lastFind) { this.resetPending(); return; }
        const opposite = ({ f: "F", F: "f", t: "T", T: "t" } as const)[this.lastFind.dir];
        this.runFind(view, opposite, this.lastFind.char);
        return;
      }
    }
    this.runMotion(view, key);
  }

  private finishChar(view: EditorView, key: string): void {
    const pending = this.awaitChar!;
    this.awaitChar = null;
    if (pending.kind === "replace") {
      if (Array.from(key).length === 1) this.replaceChar(view, key);
      this.resetPending();
      return;
    }
    this.lastFind = { dir: pending.dir, char: key };
    this.runFind(view, pending.dir, key);
  }

  private runFind(view: EditorView, dir: FindDir, char: string): void {
    const motion = this.findMotion(view, dir, char, this.takeCount());
    if (!motion) {
      this.resetPending();
      this.hooks.notice(`Pattern not found: ${char}`);
      return;
    }
    if (this.op) this.applyOperator(view, this.op, motion);
    else if (this.mode.startsWith("visual")) this.visualMove(view, motion.pos);
    else this.cursor(view, motion.pos);
    this.resetPending();
  }

  private replaceChar(view: EditorView, char: string): void {
    const n = this.takeCount();
    const doc = view.state.doc;
    const current = clampNormal(view.state, view.state.selection.main.head);
    const line = doc.lineAt(current);
    const to = Math.min(line.to, current + n);
    if (to <= current) return;
    const insert = char.repeat(to - current);
    view.dispatch({ changes: { from: current, to, insert } });
    this.cursor(view, current + insert.length - 1);
  }

  private enterVisual(view: EditorView, linewise: boolean): void {
    this.visualStart = clampNormal(view.state, view.state.selection.main.head);
    this.visualEnd = this.visualStart;
    this.setMode(linewise ? "visual line" : "visual");
    this.applyVisualSelection(view);
    this.resetPending();
  }

  private visualMove(view: EditorView, pos: number): void {
    this.visualEnd = clampNormal(view.state, pos);
    this.applyVisualSelection(view);
  }

  private applyVisualSelection(view: EditorView): void {
    const doc = view.state.doc;
    if (this.mode === "visual line") {
      const a = doc.lineAt(Math.min(this.visualStart, this.visualEnd));
      const b = doc.lineAt(Math.max(this.visualStart, this.visualEnd));
      view.dispatch({ selection: EditorSelection.range(a.from, b.to), scrollIntoView: true });
    } else {
      const from = Math.min(this.visualStart, this.visualEnd);
      const to = Math.min(doc.length, Math.max(this.visualStart, this.visualEnd) + 1);
      view.dispatch({ selection: EditorSelection.range(from, to), scrollIntoView: true });
    }
  }

  private visualKey(view: EditorView, key: string): void {
    if (key === "o") {
      const t = this.visualStart;
      this.visualStart = this.visualEnd;
      this.visualEnd = t;
      this.applyVisualSelection(view);
      return;
    }
    if (key === "v") {
      if (this.mode === "visual") this.escape(view);
      else { this.setMode("visual"); this.applyVisualSelection(view); }
      return;
    }
    if (key === "V") {
      if (this.mode === "visual line") this.escape(view);
      else { this.setMode("visual line"); this.applyVisualSelection(view); }
      return;
    }
    if (key === "d" || key === "x" || key === "c" || key === "y") {
      this.finishVisual(view, key === "x" ? "d" : (key as Operator));
      return;
    }
    if (key === "p") {
      this.visualPaste(view);
      return;
    }
    this.runMotion(view, key);
  }

  private finishVisual(view: EditorView, op: Operator): void {
    const doc = view.state.doc;
    const linewise = this.mode === "visual line";
    const start = Math.min(this.visualStart, this.visualEnd);
    const end = Math.max(this.visualStart, this.visualEnd);
    let from: number;
    if (linewise) {
      const a = doc.lineAt(start);
      const b = doc.lineAt(end);
      from = a.from;
      this.applyLines(view, op, a.number, b.number);
    } else {
      from = Math.min(start, doc.length);
      const to = Math.min(doc.length, end + 1);
      this.applyRange(view, op, from, to, false);
    }
    if (op === "y") {
      this.setMode("normal");
      this.cursor(view, from);
    } else if (op === "d") {
      this.setMode("normal");
      this.cursor(view, from);
    }
    this.resetPending();
  }

  private visualPaste(view: EditorView): void {
    if (!this.register) return;
    const doc = view.state.doc;
    const linewise = this.mode === "visual line";
    const start = Math.min(this.visualStart, this.visualEnd);
    const end = Math.max(this.visualStart, this.visualEnd);
    let from: number;
    let to: number;
    if (linewise) {
      const a = doc.lineAt(start);
      const b = doc.lineAt(end);
      from = a.from;
      to = b.number < doc.lines ? b.to + 1 : b.to;
    } else {
      from = Math.min(start, doc.length);
      to = Math.min(doc.length, end + 1);
    }
    const insert = this.register;
    view.dispatch({ changes: { from, to, insert }, selection: EditorSelection.cursor(from) });
    this.setMode("normal");
    this.cursor(view, from + Math.max(0, insert.length - 1));
    this.resetPending();
  }

  private runMotion(view: EditorView, key: string): void {
    const explicitCount = this.digits !== "";
    const count = this.takeCount();
    this.explicitCount = explicitCount;
    const total = (this.op ? this.outerCount : 1) * count;
    const m = this.motion(view, key, total);
    if (!m) {
      this.resetPending();
      return;
    }
    const keepGoal = (key === "j" || key === "k") && !this.op && !this.mode.startsWith("visual");
    const goal = this.goal;
    if (this.mode.startsWith("visual")) this.visualMove(view, m.pos);
    else if (this.op) this.applyOperator(view, this.op, m);
    else this.cursor(view, m.pos);
    this.resetPending();
    if (keepGoal) this.goal = goal;
  }

  private motion(view: EditorView, key: string, count: number): Motion | null {
    const state = view.state;
    const doc = state.doc;
    const current = clampNormal(state, this.mode.startsWith("visual") ? this.visualEnd : state.selection.main.head);
    const line = doc.lineAt(current);
    const col = current - line.from;
    const last = Math.max(0, line.length - 1);
    switch (key) {
      case "h": { const pos = line.from + Math.max(0, col - count); return { pos, raw: pos }; }
      case "l": { const pos = line.from + Math.min(last, col + count); return { pos, raw: Math.min(line.to, current + count) }; }
      case "j":
      case "k": {
        if (this.goal === null) this.goal = col;
        const number = Math.max(1, Math.min(doc.lines, line.number + (key === "j" ? count : -count)));
        const target = doc.line(number);
        const pos = target.from + Math.min(this.goal, Math.max(0, target.length - 1));
        return { pos, raw: pos, linewise: true };
      }
      case "0": return { pos: line.from, raw: line.from };
      case "^": case "_": { const pos = firstNonBlank(doc, line.number); return { pos, raw: pos }; }
      case "$": return { pos: line.from + last, raw: line.to };
      case "w": { const raw = wordForward(doc, current, count, false); return { pos: clampNormal(state, raw), raw }; }
      case "W": { const raw = wordForward(doc, current, count, true); return { pos: clampNormal(state, raw), raw }; }
      case "b": { const raw = wordBackward(doc, current, count, false); return { pos: clampNormal(state, raw), raw }; }
      case "B": { const raw = wordBackward(doc, current, count, true); return { pos: clampNormal(state, raw), raw }; }
      case "e": { const raw = wordEnd(doc, current, count, false); return { pos: clampNormal(state, raw), raw, inclusive: true }; }
      case "E": { const raw = wordEnd(doc, current, count, true); return { pos: clampNormal(state, raw), raw, inclusive: true }; }
      case "gg": {
        const number = this.explicitCount ? count : 1;
        const l = doc.line(Math.max(1, Math.min(doc.lines, number)));
        return { pos: l.from, raw: l.from, linewise: true };
      }
      case "G": {
        const number = this.explicitCount ? count : doc.lines;
        const l = doc.line(Math.max(1, Math.min(doc.lines, number)));
        return { pos: l.from, raw: l.from, linewise: true };
      }
      case "n": return this.searchMotion(false);
      case "N": return this.searchMotion(true);
      case ";": return this.lastFind ? this.findMotion(view, this.lastFind.dir, this.lastFind.char, count) : null;
      case ",": {
        if (!this.lastFind) return null;
        const opposite = ({ f: "F", F: "f", t: "T", T: "t" } as const)[this.lastFind.dir];
        return this.findMotion(view, opposite, this.lastFind.char, count);
      }
    }
    return null;
  }

  private findMotion(view: EditorView, dir: FindDir, char: string, count: number): Motion | null {
    const doc = view.state.doc;
    const current = clampNormal(view.state, this.mode.startsWith("visual") ? this.visualEnd : view.state.selection.main.head);
    const line = doc.lineAt(current);
    let p = current;
    for (let i = 0; i < count; i++) {
      let found = -1;
      if (dir === "f" || dir === "t") {
        for (let x = p + 1; x < line.to; x++) if (doc.sliceString(x, x + 1) === char) { found = x; break; }
      } else {
        for (let x = Math.min(p - 1, line.to - 1); x >= line.from; x--) if (doc.sliceString(x, x + 1) === char) { found = x; break; }
      }
      if (found < 0) return null;
      p = found;
    }
    if (dir === "f" || dir === "F") return { pos: clampNormal(view.state, p), raw: p, inclusive: true };
    const pos = dir === "t" ? p - 1 : p + 1;
    return { pos: clampNormal(view.state, pos), raw: p };
  }

  private applyOperator(view: EditorView, op: Operator, m: Motion): void {
    const doc = view.state.doc;
    const head = clampNormal(view.state, view.state.selection.main.head);
    if (m.linewise) {
      const a = doc.lineAt(head);
      const b = doc.lineAt(m.pos);
      this.applyLines(view, op, Math.min(a.number, b.number), Math.max(a.number, b.number));
      this.resetPending();
      return;
    }
    const target = m.raw ?? m.pos;
    let from: number;
    let to: number;
    if (target >= head) {
      from = head;
      to = target + (m.inclusive ? 1 : 0);
    } else {
      from = target;
      to = head;
    }
    this.applyRange(view, op, Math.max(0, Math.min(doc.length, from)), Math.max(0, Math.min(doc.length, to)), false);
    this.resetPending();
  }

  private applyRange(view: EditorView, op: Operator, from: number, to: number, linewise: boolean): void {
    if (to <= from) return;
    const doc = view.state.doc;
    const text = doc.sliceString(from, to);
    this.register = text;
    this.registerLinewise = linewise;
    if (op === "y") return;
    view.dispatch({ changes: { from, to }, selection: EditorSelection.cursor(from) });
    if (op === "c") {
      this.setMode("insert");
      this.resetPending();
    } else {
      this.cursor(view, from);
    }
  }

  private applyLines(view: EditorView, op: Operator, first: number, lastLine: number): void {
    const doc = view.state.doc;
    const a = doc.line(Math.max(1, Math.min(doc.lines, first)));
    const b = doc.line(Math.max(1, Math.min(doc.lines, lastLine)));
    const content = doc.sliceString(a.from, b.to);
    this.register = content;
    this.registerLinewise = true;
    if (op === "y") return;
    if (op === "c") {
      view.dispatch({ changes: { from: a.from, to: b.to }, selection: EditorSelection.cursor(a.from) });
      this.setMode("insert");
      this.resetPending();
      return;
    }
    const last = b.number === doc.lines;
    const from = last && a.from > 0 ? a.from - 1 : a.from;
    const deleteTo = b.number < doc.lines ? b.to + 1 : b.to;
    view.dispatch({ changes: { from, to: deleteTo }, selection: EditorSelection.cursor(from) });
    this.cursor(view, from);
  }

  private paste(view: EditorView, after: boolean, count: number): void {
    if (!this.register) return;
    for (let i = 0; i < count; i++) {
      const doc = view.state.doc;
      const head = clampNormal(view.state, view.state.selection.main.head);
      const line = doc.lineAt(head);
      if (this.registerLinewise) {
        const from = after ? line.to : line.from;
        const insert = after ? `\n${this.register}` : `${this.register}\n`;
        view.dispatch({ changes: { from, insert }, selection: EditorSelection.cursor(after ? from + 1 : from) });
        this.cursor(view, after ? from + 1 : from);
      } else {
        const at = after && head < line.to ? head + 1 : head;
        view.dispatch({ changes: { from: at, insert: this.register }, selection: EditorSelection.cursor(at) });
        this.cursor(view, at + Math.max(0, this.register.length - 1));
      }
    }
  }

  private searchMotion(backwards: boolean): Motion | null {
    return this.lastSearch ? this.findInDoc(this.lastSearch, backwards) : null;
  }

  private findInDoc(query: string, backwards: boolean): Motion | null {
    const view = this.activeView;
    if (!view || !query) return null;
    const text = view.state.doc.toString();
    const head = clampNormal(view.state, this.mode.startsWith("visual") ? this.visualEnd : view.state.selection.main.head);
    let pos: number;
    if (backwards) {
      pos = text.lastIndexOf(query, Math.max(0, head - 1));
      if (pos < 0) pos = text.lastIndexOf(query);
    } else {
      pos = text.indexOf(query, Math.min(text.length, head + 1));
      if (pos < 0) pos = text.indexOf(query);
    }
    if (pos < 0) return null;
    return { pos, raw: pos, inclusive: true };
  }

  private search(query: string, backwards: boolean, repeat: boolean): void {
    const view = this.activeView;
    if (!view) return;
    if (!query) {
      if (repeat) this.hooks.notice("No previous search pattern");
      return;
    }
    this.lastSearch = query;
    const found = this.findInDoc(query, backwards);
    if (!found) {
      this.hooks.notice(`Pattern not found: ${query}`);
      return;
    }
    this.cursor(view, found.pos);
  }

  private exCommand(command: string): void {
    const view = this.activeView;
    if (!view) return;
    this.resetPending();
    if (["wq", "wq!", "x", "xit", "q", "q!", "qa", "qa!"].includes(command)) {
      this.hooks.close();
      return;
    }
    if (command === "w" || command === "w!") {
      this.hooks.notice("draft saved");
      return;
    }
    const num = /^(\d+)$/.exec(command);
    if (num) {
      const line = Math.max(1, Math.min(view.state.doc.lines, parseInt(num[1], 10)));
      this.cursor(view, firstNonBlank(view.state.doc, line));
      return;
    }
    this.hooks.notice(`Not an editor command: ${command}`);
  }
}
