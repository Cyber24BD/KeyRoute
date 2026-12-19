export type SettingsPage =
  | "overview"
  | "endpoint"
  | "storage"
  | "keys"
  | "routing"
  | "sync"
  | "backup"
  | "cleanup";

export type SettingsSection = Exclude<SettingsPage, "overview">;
