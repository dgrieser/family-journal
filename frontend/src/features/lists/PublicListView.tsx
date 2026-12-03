import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check } from 'lucide-react';
import api from '../../api';
import { Alert, Card } from '../../ui';
import { cn } from '../../lib/cn';
import type { ShareViewProps } from '../types';
import { Linkify } from './Linkify';
import { kindIcon } from './utils';
import type { PublicList } from './types';

/** Public page of a shared list (/s/:token). With permission "check" guests can tick items. */
export const PublicListView = ({ token, permission, data, reload }: ShareViewProps) => {
  const { t } = useTranslation('lists');
  const list = data as PublicList;
  const [busy, setBusy] = useState<number | null>(null);
  const [error, setError] = useState(false);
  const canCheck = permission === 'check';

  const toggle = async (id: number, done: boolean) => {
    if (!canCheck || busy != null) return;
    setBusy(id);
    setError(false);
    try {
      await api.post(`/public/share/${token}/action`, { item_id: id, done });
    } catch {
      setError(true);
    } finally {
      setBusy(null);
      reload();
    }
  };

  return (
    <Card>
      <h1 className="text-xl font-semibold text-stone-900 flex items-center gap-2">
        <span className="text-stone-400">{kindIcon(list.kind, 20)}</span>
        {list.title}
      </h1>
      <p className="text-sm text-stone-500 mt-1">{canCheck ? t('public_hint_check') : t('public_hint_read')}</p>
      {error && (
        <Alert tone="error" className="mt-3">
          {t('public_error')}
        </Alert>
      )}
      {list.items.length === 0 ? (
        <p className="text-sm text-stone-500 mt-4">{t('no_items')}</p>
      ) : (
        <ul className="mt-4 divide-y divide-stone-100">
          {list.items.map((item) => (
            <li key={item.id} className="flex items-start gap-3 py-2">
              <button
                type="button"
                disabled={!canCheck || busy != null}
                onClick={() => toggle(item.id, !item.done)}
                aria-pressed={item.done}
                aria-label={item.done ? t('mark_open') : t('mark_done')}
                className={cn(
                  'flex-shrink-0 w-9 h-9 rounded-full border-2 flex items-center justify-center transition-colors disabled:cursor-default',
                  item.done ? 'bg-emerald-500 border-emerald-500 text-white' : 'border-stone-300 text-transparent',
                  busy === item.id && 'opacity-50',
                )}
              >
                <Check size={18} />
              </button>
              <div className={cn('flex-1 min-w-0 pt-2 text-sm break-words', item.done ? 'line-through text-stone-400' : 'text-stone-800')}>
                {item.quantity && <span className="font-semibold mr-1.5">{item.quantity}</span>}
                <Linkify text={item.text} />
              </div>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
};
