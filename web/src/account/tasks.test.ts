import { describe, expect, it } from "vitest";
import { setLang } from "../shared/i18n";
import { detailsText, triggerText, type TaskRun } from "./Tasks";

const run = (details: TaskRun["details"], result: TaskRun["result"] = "ok"): TaskRun => ({ start: 1, end: 2, result, details });

describe("the scheduled tasks' texts", () => {
  it("say each trigger", () => {
    setLang("en");
    expect(triggerText({ kind: "interval", hours: 1 })).toBe("Every hour");
    expect(triggerText({ kind: "interval", hours: 6 })).toBe("Every 6 hours");
    expect(triggerText({ kind: "interval", hours: 24 })).toBe("Every 24 hours");
    expect(triggerText({ kind: "interval", hours: 168 })).toBe("Every 7 days");
    expect(triggerText({ kind: "daily", at: "03:00" })).toBe("Daily at 03:00");
    expect(triggerText({ kind: "after_scan" })).toBe("After a scan that finds changes");
  });

  it("say what a run found, or why it failed or was skipped", () => {
    setLang("pt-BR");
    expect(detailsText("cleanup", run({ files: 3, bytes: 2048 }))).toBe("3 arquivos apagados (2 KB)");
    expect(detailsText("updates", run({ latest: "0.8.0", current: "0.7.0", newer: true }))).toBe("A versão 0.8.0 está disponível");
    expect(detailsText("updates", run({ latest: "0.7.0", current: "0.7.0", newer: false }))).toBe("Atualizado (0.7.0)");
    expect(detailsText("metadata", run({ skipped: "no_tmdb_key" }))).toContain("sem chave do TMDB");
    expect(detailsText("backup", { start: 1, end: 2, result: "failed", error: "disk full" })).toBe("disk full");
    setLang("en");
  });
});
