import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BookUser, Search } from 'lucide-react';
import { Input } from '../../../ui';
import { childrenApi, primaryPhone } from '../api';
import type { BookContact } from '../types';

/**
 * Searches the contact book (GET /contacts?search=). When the contact book is not
 * available, it shows a hint and the form stays usable for manual entry.
 */
export const ContactPicker = ({ onPick }: { onPick: (c: BookContact) => void }) => {
  const { t } = useTranslation('children');
  const [search, setSearch] = useState('');
  const [results, setResults] = useState<BookContact[]>([]);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const q = search.trim();
    if (q.length < 2) return;
    let cancelled = false;
    const timer = setTimeout(() => {
      childrenApi.searchContacts(q).then(
        (items) => {
          if (cancelled) return;
          setResults(items.slice(0, 8));
          setFailed(false);
        },
        () => {
          if (!cancelled) setFailed(true);
        },
      );
    }, 250);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [search]);

  const visible = search.trim().length >= 2 ? results : [];

  return (
    <div className="rounded-md border border-stone-200 bg-stone-50 p-3">
      <div className="flex items-center gap-2 text-xs font-medium text-stone-600 mb-2">
        <BookUser size={14} /> {t('contact_picker')}
      </div>
      <div className="relative">
        <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2 text-stone-400" />
        <Input className="pl-9" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('contact_search')} />
      </div>
      {failed && <p className="text-xs text-stone-500 mt-2">{t('contact_unavailable')}</p>}
      {visible.length > 0 && (
        <ul className="mt-2 divide-y divide-stone-100 rounded-md border border-stone-200 bg-white">
          {visible.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                className="w-full text-left px-3 py-2.5 hover:bg-violet-50 min-h-[44px]"
                onClick={() => {
                  onPick(c);
                  setSearch('');
                  setResults([]);
                }}
              >
                <span className="block text-sm font-medium text-stone-800">{c.name}</span>
                <span className="block text-xs text-stone-500">{[c.specialty, c.city, primaryPhone(c)].filter(Boolean).join(' · ')}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
};
