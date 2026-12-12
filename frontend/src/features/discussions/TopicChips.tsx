import { useTranslation } from 'react-i18next';
import { cn } from '../../lib/cn';
import type { Topic } from './types';

/** Tappable topic chips. With allowAll, an "all" chip clears the selection (value null). */
export const TopicChips = ({ value, onChange, topics, allowAll = false }: { value: Topic | null; onChange: (t: Topic | null) => void; topics: Topic[]; allowAll?: boolean }) => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const chip = (active: boolean) =>
    cn(
      'min-h-10 px-3.5 rounded-full border text-sm transition-colors whitespace-nowrap',
      active ? 'bg-violet-600 border-violet-600 text-white' : 'bg-white border-stone-200 text-stone-700 hover:bg-stone-50',
    );
  return (
    <div className="flex flex-wrap gap-2">
      {allowAll && (
        <button type="button" className={chip(value === null)} onClick={() => onChange(null)} aria-pressed={value === null}>
          {tc('all')}
        </button>
      )}
      {topics.map((tp) => (
        <button key={tp} type="button" className={chip(value === tp)} onClick={() => onChange(tp)} aria-pressed={value === tp}>
          {t(`topic_${tp}`)}
        </button>
      ))}
    </div>
  );
};
