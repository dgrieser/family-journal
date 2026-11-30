import api from '../../api';
import type { PaginatedResponse, Person } from '../../types';
import { useAsync } from '../../lib/useAsync';

/** All persons of the family, children first. */
export const useAllPersons = () =>
  useAsync(
    () =>
      api
        .get<PaginatedResponse<Person>>('/persons', { params: { pageSize: 100 } })
        .then((r) => [...r.data.items].sort((a, b) => Number(b.is_child) - Number(a.is_child) || a.name.localeCompare(b.name))),
    [],
  );
