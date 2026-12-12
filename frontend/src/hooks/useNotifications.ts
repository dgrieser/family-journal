import { useEffect } from 'react';
import { create } from 'zustand';
import api from '../api';
import { useAuthStore } from '../store';
import type { Notification } from '../types';

interface NotificationState {
  items: Notification[];
  unread: number;
  load: () => Promise<void>;
  markRead: (id?: number) => Promise<void>;
}

// Bumped when the user or family changes, so responses for the previous member are dropped.
let identityVersion = 0;

export const useNotificationStore = create<NotificationState>((set, get) => ({
  items: [],
  unread: 0,
  load: async () => {
    if (!useAuthStore.getState().user?.family) return;
    const version = identityVersion;
    try {
      const res = await api.get<{ items: Notification[]; unread: number }>('/notifications', { params: { limit: 50 } });
      if (version !== identityVersion) return;
      const { items, unread } = res.data;
      // Unread notifications older than the newest 50 are loaded as well, so every
      // counted notification can be reached.
      if (items.filter((item) => !item.read_at).length < Math.min(unread, 50)) {
        const older = await api.get<{ items: Notification[]; unread: number }>('/notifications', { params: { limit: 50, unread: true } });
        if (version !== identityVersion) return;
        const visible = new Set(items.map((item) => item.id));
        set({ items: [...items, ...older.data.items.filter((item) => !visible.has(item.id))], unread: older.data.unread });
      } else {
        set({ items, unread });
      }
    } catch {
      /* keep old state */
    }
  },
  markRead: async (id?: number) => {
    await api.post(id ? `/notifications/${id}/read` : '/notifications/read-all');
    await get().load();
  },
}));

useAuthStore.subscribe(({ user }, previous) => {
  if (user?.id === previous.user?.id && user?.family?.id === previous.user?.family?.id) return;
  identityVersion++;
  useNotificationStore.setState({ items: [], unread: 0 });
});

// One shared poller for all mounted counters (desktop and mobile navigation).
let pollUsers = 0;
let stopPolling: (() => void) | undefined;

/** Unread count, refreshed every 60 seconds and when the window gets focus. */
export const useNotificationCount = () => {
  const unread = useNotificationStore((s) => s.unread);
  useEffect(() => {
    if (pollUsers++ === 0) {
      const refresh = () => void useNotificationStore.getState().load();
      refresh();
      const timer = window.setInterval(refresh, 60_000);
      window.addEventListener('focus', refresh);
      stopPolling = () => {
        window.clearInterval(timer);
        window.removeEventListener('focus', refresh);
      };
    }
    return () => {
      if (--pollUsers === 0) {
        stopPolling?.();
        stopPolling = undefined;
      }
    };
  }, []);
  return unread;
};
