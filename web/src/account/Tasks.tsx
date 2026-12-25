// The scheduled tasks (GET /api/tasks), as Jellyfin's: each one's last run and what it found, the next time it
// runs, a button to run it now (or stop it), and its triggers, which can be changed.
import { useEffect, useState } from "preact/hooks";
import { api, errorText, json } from "../shared/api";
import { currentLang, decimal, t, tn, type Key } from "../shared/i18n";

export interface TaskTrigger {
  kind: "interval" | "daily" | "startup" | "after_scan";
  hours?: number;
  at?: string;
}

export interface TaskRun {
  start: number;
  end: number;
  result: "ok" | "failed" | "cancelled";
  details?: Record<string, string | number | boolean>;
  error?: string;
}

export interface Task {
  id: string;
  running: boolean;
  progress?: number;
  triggers: TaskTrigger[];
  defaults: TaskTrigger[];
  custom: boolean;
  last: TaskRun | null;
  next: number;
}

const TASK_NAMES = ["scan", "metadata", "thumbs", "cleanup", "backup", "optimize", "updates"] as const;
type TaskName = (typeof TASK_NAMES)[number];
const known = (id: string): id is TaskName => (TASK_NAMES as readonly string[]).indexOf(id) !== -1;

function when(unix: number): string {
  return new Date(unix * 1000).toLocaleString(currentLang(), { dateStyle: "short", timeStyle: "short" });
}

/** A size, in the unit that fits it (KB, MB or GB). */
function bytes(n: number): string {
  if (n < 1048576) return Math.round(n / 1024) + " KB";
  if (n < 1073741824) return decimal(n / 1048576) + " MB";
  return decimal(n / 1073741824) + " GB";
}

function lasted(run: TaskRun): string {
  const s = Math.max(0, run.end - run.start);
  if (s < 60) return t("task.seconds", { n: s });
  return t("task.minutes", { n: Math.round(s / 60) });
}

/** What a trigger says ("Every 6 hours", "Daily at 03:00"). */
export function triggerText(tr: TaskTrigger): string {
  const h = tr.hours || 0;
  if (tr.kind === "interval") return h >= 48 && h % 24 === 0 ? tn("task.everyDays", h / 24) : tn("task.every", h);
  if (tr.kind === "daily") return t("task.daily", { at: tr.at || "" });
  return t(tr.kind === "startup" ? "task.startup" : "task.afterScan");
}

/** What a run found, in words, by the task. */
export function detailsText(id: string, run: TaskRun): string {
  if (run.result === "failed") return run.error || "";
  if (run.result === "cancelled") return "";
  const d = run.details || {};
  const n = (k: string) => Number(d[k] || 0);
  if (typeof d.skipped === "string") {
    const key = ("task.skipped." + d.skipped) as Key;
    return t(key);
  }
  switch (id) {
    case "scan": return t("task.found.scan", { discs: n("discs"), dvds: n("dvds") }) + (n("unreadable") ? " · " + t("task.found.unreadable", { n: n("unreadable") }) : "");
    case "metadata": return t("task.found.metadata", { refreshed: n("refreshed"), found: n("found"), photos: n("photos") }) + (n("failed") ? " · " + t("task.found.failed", { n: n("failed") }) : "");
    case "thumbs": return t("task.found.thumbs", { n: n("made") });
    case "cleanup": return t("task.found.cleanup", { n: n("files"), size: bytes(n("bytes")) });
    case "backup": return String(d.file || "");
    case "optimize": return t("task.found.optimize", { size: bytes(n("bytes")) });
    case "updates":
      if (!d.latest) return t("task.found.noRelease");
      return d.newer ? t("task.found.newer", { latest: String(d.latest) }) : t("task.found.current", { current: String(d.current) });
  }
  return "";
}

function TriggerEditor({ task, onSaved, onClose }: { task: Task; onSaved(list: Task[]): void; onClose(): void }) {
  const [list, setList] = useState<TaskTrigger[]>(task.triggers);
  const [kind, setKind] = useState<TaskTrigger["kind"]>("interval");
  const [hours, setHours] = useState(24);
  const [at, setAt] = useState("03:00");
  const [note, setNote] = useState("");

  function add() {
    const tr: TaskTrigger = kind === "interval" ? { kind, hours } : kind === "daily" ? { kind, at } : { kind };
    if (list.some((x) => triggerText(x) === triggerText(tr))) return;
    setList([...list, tr]);
  }
  async function send(opts: RequestInit) {
    setNote("");
    try {
      const res = await api<{ tasks: Task[] }>("/api/tasks/" + task.id + "/triggers", opts);
      onSaved(res.tasks);
      onClose();
    } catch (err) {
      setNote(errorText(err, t("ed.saveFailed")));
    }
  }

  return (
    <div class="task-editor">
      <ul class="task-triggers">
        {list.length === 0 && <li class="muted">{t("task.noTriggers")}</li>}
        {list.map((tr, i) => (
          <li key={i}>
            <span>{triggerText(tr)}</span>
            <button type="button" onClick={() => setList(list.filter((_, j) => j !== i))}>{t("task.remove")}</button>
          </li>
        ))}
      </ul>
      <div class="task-add">
        <select aria-label={t("task.kind")} value={kind} onChange={(e) => setKind((e.target as HTMLSelectElement).value as TaskTrigger["kind"])}>
          <option value="interval">{t("task.kind.interval")}</option>
          <option value="daily">{t("task.kind.daily")}</option>
          <option value="startup">{t("task.startup")}</option>
          <option value="after_scan">{t("task.afterScan")}</option>
        </select>
        {kind === "interval" && (
          <label>{t("task.hours")}
            <input type="number" min={1} max={720} value={hours} onInput={(e) => setHours(Number((e.target as HTMLInputElement).value))} />
          </label>
        )}
        {kind === "daily" && (
          <label>{t("task.at")}
            <input type="time" value={at} onInput={(e) => setAt((e.target as HTMLInputElement).value)} />
          </label>
        )}
        <button type="button" onClick={add}>{t("task.add")}</button>
      </div>
      {note && <p class="error">{note}</p>}
      <div class="task-actions">
        <button type="button" class="primary" onClick={() => send(json("PUT", { triggers: list }))}>{t("save")}</button>
        {task.custom && <button type="button" onClick={() => send({ method: "DELETE" })}>{t("task.defaults")}</button>}
        <button type="button" onClick={onClose}>{t("cancel")}</button>
      </div>
    </div>
  );
}

function TaskItem({ task, onChange }: { task: Task; onChange(list: Task[]): void }) {
  const [editing, setEditing] = useState(false);
  const [note, setNote] = useState("");
  const id = known(task.id) ? task.id : null;

  async function act(what: "run" | "cancel") {
    setNote("");
    try {
      onChange((await api<{ tasks: Task[] }>("/api/tasks/" + task.id + "/" + what, { method: "POST" })).tasks);
    } catch (err) {
      setNote(errorText(err, t("task.failed")));
    }
  }

  const last = task.last;
  const found = last ? detailsText(task.id, last) : "";
  const updateURL = task.id === "updates" && last?.details?.newer && typeof last.details.url === "string" ? last.details.url : "";
  return (
    <li class="task" id={"task-" + task.id}>
      <div class="task-head">
        <div class="task-text">
          <strong>{id ? t(("task.name." + id) as Key) : task.id}</strong>
          {id && <span class="muted small">{t(("task.about." + id) as Key)}</span>}
        </div>
        {task.running
          ? <button type="button" onClick={() => act("cancel")}>{t("task.stop")}</button>
          : <button type="button" class="primary" onClick={() => act("run")}>{t("task.run")}</button>}
      </div>
      {task.running ? (
        <div class="thumbs-progress small">
          <span>{t("task.running", { n: task.progress || 0 })}</span>
          <progress max={100} value={task.progress || 0} aria-label={t("task.running", { n: task.progress || 0 })} />
        </div>
      ) : (
        <p class="small task-status">
          {last
            ? <span class={last.result === "failed" ? "error" : ""}>
                {t(("task.result." + last.result) as Key, { when: when(last.end), took: lasted(last) })}
                {found && " · " + found}
                {updateURL && <> · <a href={updateURL} target="_blank" rel="noopener">{t("task.release")}</a></>}
              </span>
            : <span class="muted">{t("task.never")}</span>}
          {task.next > 0 && <span class="muted"> · {t("task.next", { when: when(task.next) })}</span>}
        </p>
      )}
      <p class="small task-when">
        <span class="muted">{task.triggers.length ? task.triggers.map(triggerText).join(" · ") : t("task.noTriggers")}</span>
        {!editing && <button type="button" class="link" onClick={() => setEditing(true)}>{t("task.edit")}</button>}
      </p>
      {editing && <TriggerEditor task={task} onSaved={onChange} onClose={() => setEditing(false)} />}
      {note && <p class="error small">{note}</p>}
    </li>
  );
}

export function Tasks() {
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [note, setNote] = useState("");
  const [version, setVersion] = useState(0); // a change made here: the next poll comes soon

  useEffect(() => {
    let timer = 0;
    let gone = false;
    const load = () => api<{ tasks: Task[] }>("/api/tasks").then((x) => {
      if (gone) return;
      setTasks(x.tasks);
      setNote("");
      timer = window.setTimeout(load, x.tasks.some((k) => k.running) ? 1500 : 10000);
    }, (err) => {
      if (gone) return;
      setNote(errorText(err, t("set.loadFailed")));
      timer = window.setTimeout(load, 10000);
    });
    load();
    return () => { gone = true; clearTimeout(timer); };
  }, [version]);

  const changed = (list: Task[]) => { setTasks(list); setVersion((v) => v + 1); };
  return (
    <section class="panel" id="tasks">
      <h3>{t("task.title")}</h3>
      <p class="muted small">{t("task.intro")}</p>
      {!tasks ? <p class={note ? "error" : "muted"}>{note || t("loading")}</p> : (
        <ul class="task-list">
          {tasks.map((x) => <TaskItem key={x.id} task={x} onChange={changed} />)}
        </ul>
      )}
    </section>
  );
}
