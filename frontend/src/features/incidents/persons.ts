import { fetchAllPersons } from '../../persons';
import { useAsync } from '../../lib/useAsync';

/** All persons of the family, children first. */
export const useAllPersons = () =>
  useAsync(
    () =>
      fetchAllPersons().then((people) => people.sort((a, b) => Number(b.is_child) - Number(a.is_child) || a.name.localeCompare(b.name))),
    [],
  );
