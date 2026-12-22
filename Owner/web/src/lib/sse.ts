import type { SystemSnapshot } from './types';

export type ConnectionState = 'connecting' | 'live' | 'reconnecting' | 'offline';

export interface SSEController {
  close: () => void;
}

export function connectHealthStream(handlers: {
  onSnapshot: (snap: SystemSnapshot) => void;
  onState: (state: ConnectionState) => void;
}): SSEController {
  let es: EventSource | null = null;
  let retryTimer: number | null = null;
  let closed = false;
  let attempt = 0;

  const open = () => {
    if (closed) return;
    handlers.onState(attempt === 0 ? 'connecting' : 'reconnecting');

    es = new EventSource('/api/owner/stream', { withCredentials: true });

    es.onopen = () => {
      attempt = 0;
      handlers.onState('live');
    };

    es.addEventListener('health', (ev) => {
      try {
        const parsed = JSON.parse((ev as MessageEvent<string>).data) as { data?: SystemSnapshot };
        if (parsed?.data) {
          handlers.onSnapshot(parsed.data);
          handlers.onState('live');
        }
      } catch {
        // Ignore malformed event frame.
      }
    });

    es.onerror = () => {
      if (es) {
        es.close();
        es = null;
      }
      if (closed) return;
      attempt = Math.min(attempt + 1, 6);
      const delay = Math.min(1000 * 2 ** (attempt - 1), 15000);
      handlers.onState('reconnecting');
      retryTimer = window.setTimeout(open, delay);
    };
  };

  open();

  return {
    close: () => {
      closed = true;
      if (retryTimer !== null) {
        window.clearTimeout(retryTimer);
        retryTimer = null;
      }
      if (es) {
        es.close();
        es = null;
      }
      handlers.onState('offline');
    },
  };
}
