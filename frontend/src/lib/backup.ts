import type {
  Counts,
  ImportPreview,
  ImportSummary,
  SectionPlan,
  SectionSelection,
} from "../../bindings/keyroute/internal/backup/models";

export type SectionKey = keyof SectionSelection;
export type ImportKey = Exclude<SectionKey, "settings">;

export interface SectionDef {
  key: SectionKey;
  label: string;
  hint: string;
  requires?: SectionKey[];
}

export interface ImportSectionDef extends Omit<SectionDef, "key"> {
  key: ImportKey;
}

export const SECTION_DEFS: SectionDef[] = [
  { key: "providers", label: "Providers", hint: "Endpoints and API keys" },
  { key: "models", label: "Models", hint: "Routing order and pricing", requires: ["providers"] },
  { key: "credits", label: "Provider credits", hint: "Top-up history", requires: ["providers"] },
  { key: "apiKeys", label: "Local API keys", hint: "Local kr_local_ keys" },
  { key: "projects", label: "Projects", hint: "OpenCode project bindings" },
  { key: "settings", label: "Settings", hint: "Reference only; never applied" },
  { key: "usage", label: "Usage history", hint: "Token and cost records", requires: ["providers", "models"] },
  { key: "logs", label: "Request logs", hint: "Recent request summaries", requires: ["providers", "models"] },
  { key: "attempts", label: "Routing attempts", hint: "Retry and fallback trace", requires: ["providers", "models"] },
  { key: "notifications", label: "Notifications", hint: "Alerts and warnings" },
];

export const IMPORT_SECTION_DEFS: ImportSectionDef[] = SECTION_DEFS.filter(
  (s): s is ImportSectionDef => s.key !== "settings",
);

const SECTION_LABELS: Record<string, string> = {
  providers: "Providers",
  models: "Models",
  credits: "Credits",
  apiKeys: "API keys",
  projects: "Projects",
  settings: "Settings",
  usage: "Usage",
  logs: "Logs",
  attempts: "Attempts",
  notifications: "Notifications",
};

export function sectionLabel(key: string): string {
  return SECTION_LABELS[key] ?? key;
}

export function allSelected(): SectionSelection {
  return {
    providers: true,
    models: true,
    credits: true,
    apiKeys: true,
    projects: true,
    settings: true,
    usage: true,
    logs: true,
    attempts: true,
    notifications: true,
  };
}

export function cloneSelection(sel: SectionSelection): SectionSelection {
  return {
    providers: sel.providers,
    models: sel.models,
    credits: sel.credits,
    apiKeys: sel.apiKeys,
    projects: sel.projects,
    settings: sel.settings,
    usage: sel.usage,
    logs: sel.logs,
    attempts: sel.attempts,
    notifications: sel.notifications,
  };
}

function requirementsFor(key: SectionKey): SectionKey[] {
  return SECTION_DEFS.find((s) => s.key === key)?.requires ?? [];
}

export function depsMet(sel: SectionSelection, key: SectionKey): boolean {
  return requirementsFor(key).every((dep) => sel[dep]);
}

export function missingDependencies(sel: SectionSelection, key: SectionKey): string[] {
  return requirementsFor(key)
    .filter((dep) => !sel[dep])
    .map((dep) => sectionLabel(dep));
}

/** Unchecking a parent section also clears everything that depends on it. */
export function clearDependents(sel: SectionSelection, changed: SectionKey): void {
  for (const def of SECTION_DEFS) {
    if (def.requires?.includes(changed) && sel[def.key]) {
      sel[def.key] = false;
    }
  }
}

export function selectedExportCount(sel: SectionSelection): number {
  return SECTION_DEFS.reduce((n, def) => n + (sel[def.key] ? 1 : 0), 0);
}

export function sectionPlan(preview: ImportPreview, key: ImportKey): SectionPlan {
  switch (key) {
    case "providers":
      return preview.providers;
    case "models":
      return preview.models;
    case "credits":
      return preview.credits;
    case "apiKeys":
      return preview.apiKeys;
    case "projects":
      return preview.projects;
    case "usage":
      return preview.usage;
    case "logs":
      return preview.logs;
    case "attempts":
      return preview.attempts;
    case "notifications":
      return preview.notifications;
    default:
      return { total: 0, add: 0, duplicate: 0, skipped: 0 };
  }
}

export function previewNewTotal(preview: ImportPreview, sel: SectionSelection): number {
  return IMPORT_SECTION_DEFS.reduce(
    (sum, def) => sum + (sel[def.key] ? sectionPlan(preview, def.key).add : 0),
    0,
  );
}

export function previewSkippedTotal(preview: ImportPreview): number {
  return IMPORT_SECTION_DEFS.reduce((sum, def) => {
    const plan = sectionPlan(preview, def.key);
    return sum + plan.duplicate + plan.skipped;
  }, 0);
}

export function countSummary(c: Counts): string {
  const rows: [number, string][] = [
    [c.providers, "provider"],
    [c.models, "model"],
    [c.credits, "credit"],
    [c.apiKeys, "local API key"],
    [c.projects, "project"],
    [c.settings, "setting"],
    [c.usage, "usage event"],
    [c.logs, "request log"],
    [c.attempts, "routing attempt"],
    [c.notifications, "notification"],
  ];
  return rows
    .filter(([n]) => n > 0)
    .map(([n, one]) => `${n} ${one}${n === 1 ? "" : "s"}`)
    .join(" · ");
}

export function importSummaryText(s: ImportSummary): string {
  const rows: [number, string][] = [
    [s.providers, "provider"],
    [s.models, "model"],
    [s.credits, "credit"],
    [s.apiKeys, "local API key"],
    [s.projects, "project"],
    [s.usage, "usage event"],
    [s.logs, "request log"],
    [s.attempts, "routing attempt"],
    [s.notifications, "notification"],
  ];
  const parts = rows
    .filter(([n]) => n > 0)
    .map(([n, one]) => `${n} ${one}${n === 1 ? "" : "s"}`);
  return parts.length > 0 ? parts.join(" · ") : "No new items were added";
}

export function runeLength(value: string): number {
  return Array.from(value).length;
}

export interface PasswordStrength {
  score: 0 | 1 | 2 | 3 | 4;
  label: string;
  barClass: string;
  textClass: string;
}

export function passwordStrength(password: string): PasswordStrength {
  if (password.length === 0) {
    return { score: 0, label: "—", barClass: "bg-line", textClass: "text-muted" };
  }
  const len = runeLength(password);
  if (len < 12) {
    return { score: 0, label: "Too short", barClass: "bg-bad", textClass: "text-bad" };
  }
  let variety = 0;
  if (/[a-z]/.test(password)) variety++;
  if (/[A-Z]/.test(password)) variety++;
  if (/[0-9]/.test(password)) variety++;
  if (/[^A-Za-z0-9]/.test(password)) variety++;

  let score = 1;
  if (len >= 16) score++;
  if (len >= 20) score++;
  if (variety >= 3) score++;
  if (variety <= 1) score--;
  score = Math.max(1, Math.min(4, score));

  switch (score) {
    case 1:
      return { score: 1, label: "Weak", barClass: "bg-bad", textClass: "text-bad" };
    case 2:
      return { score: 2, label: "Fair", barClass: "bg-warn", textClass: "text-warn" };
    case 3:
      return { score: 3, label: "Strong", barClass: "bg-ok", textClass: "text-ok" };
    default:
      return { score: 4, label: "Very strong", barClass: "bg-ok", textClass: "text-ok" };
  }
}

export function formatBackupBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function defaultBackupName(): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, "0");
  return `keyroute-backup-${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}.krbak`;
}
