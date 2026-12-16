export type ToastKind = "success" | "error" | "info";

export interface Toast {
  id: number;
  kind: ToastKind;
  message: string;
}

class ToastStore {
  items = $state<Toast[]>([]);
  private nextId = 1;

  push(kind: ToastKind, message: string) {
    const id = this.nextId++;
    this.items = [...this.items, { id, kind, message }];
    setTimeout(() => this.dismiss(id), kind === "error" ? 6000 : 3500);
  }

  success(message: string) {
    this.push("success", message);
  }

  error(message: string) {
    this.push("error", message);
  }

  info(message: string) {
    this.push("info", message);
  }

  dismiss(id: number) {
    this.items = this.items.filter((t) => t.id !== id);
  }
}

export const toasts = new ToastStore();
