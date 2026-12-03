import { create } from 'zustand';
import type { Features, Profile } from './types';
import api from './api';

interface AuthState {
  user: Profile | null;
  setUser: (user: Profile | null) => void;
  /** Reloads /auth/profile (after family or role changes). */
  refresh: () => Promise<void>;
  isAuthenticated: boolean;
  initialized: boolean;
}

export const useAuthStore = create<AuthState>((set) => ({
  user: null,
  isAuthenticated: false,
  initialized: false,
  setUser: (user) => set({ user, isAuthenticated: !!user, initialized: true }),
  refresh: async () => {
    try {
      const res = await api.get<Profile>('/auth/profile');
      set({ user: res.data, isAuthenticated: true, initialized: true });
    } catch {
      set({ user: null, isAuthenticated: false, initialized: true });
    }
  },
}));

/** Capability check against the member role of the current user (see backend permissions.go). */
export const useCan = () => {
  const caps = useAuthStore((s) => s.user?.capabilities);
  return (cap: string) => !!caps?.includes(cap);
};

interface FeatureState {
  features: Features | null;
  load: () => Promise<void>;
}

export const useFeatures = create<FeatureState>((set) => ({
  features: null,
  load: async () => {
    try {
      const res = await api.get<Features>('/features');
      set({ features: res.data });
    } catch {
      set({ features: null });
    }
  },
}));
