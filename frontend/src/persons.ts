import api from './api';
import type { PaginatedResponse, Person } from './types';

const DEFAULT_PERSON_SEARCH_PAGE_SIZE = 10;

export const searchPersons = async (
  search: string,
  pageSize = DEFAULT_PERSON_SEARCH_PAGE_SIZE
): Promise<Person[]> => {
  const response = await api.get<PaginatedResponse<Person>>('/persons', {
    params: {
      page: 1,
      pageSize,
      search
    }
  });

  return response.data.items;
};

/** All persons of the family (every page), optionally only children. */
export const fetchAllPersons = async (opts: { children?: boolean } = {}): Promise<Person[]> => {
  const params = { pageSize: 100, ...(opts.children ? { children: true } : {}) };
  const first = await api.get<PaginatedResponse<Person>>('/persons', { params: { ...params, page: 1 } });
  const people = [...first.data.items];
  for (let page = 2; page <= first.data.pagination.totalPages; page++) {
    const res = await api.get<PaginatedResponse<Person>>('/persons', { params: { ...params, page } });
    people.push(...res.data.items);
  }
  return people;
};
