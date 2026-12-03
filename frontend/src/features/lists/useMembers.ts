import api from '../../api';
import { useAsync } from '../../lib/useAsync';
import type { FamilyMember } from '../../types';

/** Members of the family (GET /family). Shared by lists, handovers and finances. */
export const useMembers = (): FamilyMember[] => {
  const { data } = useAsync(() => api.get<{ members: FamilyMember[] }>('/family').then((r) => r.data.members), []);
  return data ?? [];
};
