import { useEffect } from 'react';
import { create } from 'zustand';
import api from '../api';
import type { Notification } from '../types';

interface NotificationState {
  items: Notification[];
  unread: number;
  load: () => Promise<void>;
  markRead: (id?: number) => Promise<void>;
}

export const useNotificationStore = create<NotificationState>((set, get) => ({
  items: [],
  unread: 0,
  load: async () => {
    try {
      const res = await api.get<{ items: Notification[]; unread: number }>('/notifications', { params: { limit: 50 } });
      set({ items: res.data.items, unread: res.data.unread });
    } catch {
      /* keep old state */
    }
  },
  markRead: async (id?: number) => {
    await api.post(id ? `/notifications/${id}/read` : '/notifications/read-all');
    await get().load();
  },
}));

/** Unread count, refreshed every 60 seconds and when the window gets focus. */
export const useNotificationCount = () => {
  const { unread, load } = useNotificationStore();
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 60_000);
    const onFocus = () => void load();
    window.addEventListener('focus', onFocus);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', onFocus);
    };
  }, [load]);
  return unread;
};
