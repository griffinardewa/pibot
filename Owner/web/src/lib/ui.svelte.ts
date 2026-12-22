export type ToastKind = 'ok' | 'error' | 'info';

export interface ToastItem {
  id: number;
  kind: ToastKind;
  message: string;
}

export interface ConfirmRequest {
  title: string;
  message: string;
  confirmLabel?: string;
  danger?: boolean;
}

let nextId = 1;
let resolveConfirm: ((accepted: boolean) => void) | null = null;

export const ui = $state<{
  toasts: ToastItem[];
  confirmModal: ConfirmRequest | null;
}>({
  toasts: [],
  confirmModal: null,
});

export function toast(message: string, kind: ToastKind = 'info', durationMs = 3400) {
  const id = nextId++;
  ui.toasts = [...ui.toasts, { id, kind, message }];
  window.setTimeout(() => {
    ui.toasts = ui.toasts.filter((t) => t.id !== id);
  }, durationMs);
}

export function dismissToast(id: number) {
  ui.toasts = ui.toasts.filter((t) => t.id !== id);
}

export function askConfirm(req: ConfirmRequest): Promise<boolean> {
  if (resolveConfirm) {
    resolveConfirm(false);
    resolveConfirm = null;
  }
  ui.confirmModal = req;
  return new Promise((resolve) => {
    resolveConfirm = resolve;
  });
}

export function answerConfirm(accepted: boolean) {
  ui.confirmModal = null;
  if (resolveConfirm) {
    const fn = resolveConfirm;
    resolveConfirm = null;
    fn(accepted);
  }
}
