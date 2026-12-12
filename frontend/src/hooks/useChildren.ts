import { useEffect } from 'react';
import { create } from 'zustand';
import { useAuthStore } from '../store';
import { fetchAllPersons } from '../persons';
import type { Person } from '../types';

interface ChildrenState {
  children: Person[];
  /** Family the cached children belong to; null = nothing loaded. */
  familyId: number | null;
  load: (familyId: number, force?: boolean) => Promise<void>;
}

const useChildrenStore = create<ChildrenState>((set, get) => ({
  children: [],
  familyId: null,
  load: async (familyId, force = false) => {
    if (get().familyId === familyId && !force) return;
    const children = await fetchAllPersons({ children: true });
    // Drop a late answer for a family the user has left meanwhile.
    if (useAuthStore.getState().user?.family?.id === familyId) set({ children, familyId });
  },
}));

/** Children of the current family (persons with is_child), cached per family. */
export const useChildren = () => {
  const familyId = useAuthStore((s) => s.user?.family?.id ?? null);
  const { children, familyId: cachedFor, load } = useChildrenStore();
  useEffect(() => {
    if (familyId != null) void load(familyId);
  }, [familyId, load]);
  return familyId != null && cachedFor === familyId ? children : [];
};

/** Forces a reload after persons changed. */
export const reloadChildren = () => {
  const familyId = useAuthStore.getState().user?.family?.id;
  return familyId != null ? useChildrenStore.getState().load(familyId, true) : Promise.resolve();
};
