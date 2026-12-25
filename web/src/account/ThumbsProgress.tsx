// The progress of the chapters' thumbnails, which the catalog makes in the background (GET /api/thumbs).
import { useEffect, useState } from "preact/hooks";
import { api } from "../shared/api";
import { t } from "../shared/i18n";

export interface ThumbsStatus {
  available: boolean; // false: no ffmpeg in the catalog's image
  working?: boolean;
  done?: number;
  total?: number;
  disc?: string; // the disc being worked on
}

export function ThumbsProgress() {
  const [s, setS] = useState<ThumbsStatus | null>(null);
  useEffect(() => {
    let timer = 0;
    let gone = false;
    const load = () => api<ThumbsStatus>("/api/thumbs").then((x) => {
      if (gone) return;
      setS(x);
      timer = window.setTimeout(load, x.working ? 2000 : 10000);
    }, () => { if (!gone) timer = window.setTimeout(load, 10000); });
    load();
    return () => { gone = true; clearTimeout(timer); };
  }, []);
  if (!s) return null;
  if (!s.available) return <p class="muted small" id="thumbs-progress">{t("thumbs.unavailable")}</p>;
  if (!s.working) return <p class="muted small" id="thumbs-progress">{t("thumbs.ready")}</p>;
  const done = s.done || 0;
  const total = Math.max(s.total || 0, done);
  return (
    <div class="thumbs-progress small" id="thumbs-progress">
      <span>{t("thumbs.working", { done, total })}{s.disc ? " · " + s.disc : ""}</span>
      <progress max={total || 1} value={done} aria-label={t("thumbs.title")} />
    </div>
  );
}
