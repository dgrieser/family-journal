import api from '../../api';
import type { FamilyMember } from '../../types';
import { useAsync } from '../../lib/useAsync';

/** Members who may take part in discussions (everyone except viewers). */
export const useDiscussionMembers = () =>
  useAsync(
    () => api.get<{ members: FamilyMember[] }>('/family').then((r) => r.data.members.filter((m) => m.role !== 'viewer')),
    [],
  );
