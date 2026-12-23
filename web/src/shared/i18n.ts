// The pages' texts in the user's language: English (the main one, in locales/en.ts) or Brazilian Portuguese
// (locales/pt-BR.ts). The language is the one chosen (kept in the browser as "streamisoLang"), else the
// browser's own, else English.
//
// A text may name values in braces ("Season {n}"). A key with ".one" and ".other" forms is for counts: tn()
// picks the form for the number and gives it as {n}.
import type { ComponentChild } from "preact";
import { en } from "./locales/en";
import { ptBR } from "./locales/pt-BR";

export type Key = keyof typeof en;
export type Lang = "en" | "pt-BR";
type Params = Record<string, string | number>;

export const LANGS: Record<Lang, Record<Key, string>> = { en, "pt-BR": ptBR };
const STORED = "streamisoLang";

/** The language for a list of browser languages ("pt-PT" and "pt" read Brazilian Portuguese too). */
export function pickLang(wanted: readonly string[]): Lang {
  for (const w of wanted) {
    const l = String(w || "").toLowerCase();
    if (l === "pt" || l.indexOf("pt-") === 0) return "pt-BR";
    if (l === "en" || l.indexOf("en-") === 0) return "en";
  }
  return "en";
}

function detect(): Lang {
  try {
    const chosen = localStorage.getItem(STORED);
    if (chosen === "en" || chosen === "pt-BR") return chosen;
  } catch {
    /* no localStorage */
  }
  if (typeof navigator === "undefined") return "en";
  return pickLang(navigator.languages && navigator.languages.length ? navigator.languages : [navigator.language]);
}

let lang: Lang = detect();
let dict = LANGS[lang];

export function currentLang(): Lang {
  return lang;
}

/** Changes the language of the texts given from now on; remember keeps the choice in the browser. */
export function setLang(l: Lang, remember = false): void {
  lang = l;
  dict = LANGS[l];
  if (typeof document !== "undefined") document.documentElement.lang = l;
  if (remember) {
    try {
      localStorage.setItem(STORED, l);
    } catch {
      /* ignore */
    }
  }
}

function fill(text: string, params?: Params): string {
  if (!params) return text;
  return text.replace(/\{(\w+)\}/g, (m, name) => (Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : m));
}

/** The text of a key. */
export function t(key: Key, params?: Params): string {
  return fill(dict[key] !== undefined ? dict[key] : en[key], params);
}

/** Whether there is a text for this key (codes from the API may be new to this page). */
export function has(key: string): key is Key {
  return Object.prototype.hasOwnProperty.call(en, key);
}

/** A count: base + ".one" for 1, base + ".other" for any other number; the number is {n}. */
export function tn(base: string, n: number, params?: Params): string {
  const key = base + (n === 1 ? ".one" : ".other");
  return has(key) ? t(key, { n, ...params }) : String(n);
}

/** A text with parts that are elements ("click {refresh}" with refresh a <b>): strings and those parts. */
export function tParts(key: Key, parts: Record<string, ComponentChild>): ComponentChild[] {
  const out: ComponentChild[] = [];
  const text = t(key);
  const re = /\{(\w+)\}/g;
  let at = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text))) {
    if (!Object.prototype.hasOwnProperty.call(parts, m[1])) continue;
    out.push(text.slice(at, m.index), parts[m[1]]);
    at = m.index + m[0].length;
  }
  out.push(text.slice(at));
  return out.filter((p) => p !== "");
}

/** A number with one decimal, as written in the language ("1.5" or "1,5"). */
export function decimal(x: number): string {
  try {
    return x.toLocaleString(lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  } catch {
    return x.toFixed(1);
  }
}

if (typeof document !== "undefined") document.documentElement.lang = lang;
