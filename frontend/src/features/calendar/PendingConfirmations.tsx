import { useTranslation } from 'react-i18next';
import { BellRing } from 'lucide-react';
import { Card } from '../../ui';
import { formatDate, formatDateTime } from '../../lib/format';
import type { PendingConfirmation } from './types';
import { ConfirmationAnswer } from './ConfirmationAnswer';

/** Confirmation requests waiting for the current user. */
export const PendingConfirmations = ({
  items,
  onChanged,
  onOpen,
  onError,
}: {
  items: PendingConfirmation[];
  onChanged: () => void;
  onOpen: (eventId: number, start: string) => void;
  onError: (msg: string) => void;
}) => {
  const { t } = useTranslation('calendar');
  if (items.length === 0) return null;
  return (
    <Card className="mb-4 border-amber-200 bg-amber-50/60">
      <h2 className="flex items-center gap-2 text-sm font-semibold text-amber-900 mb-3">
        <BellRing size={16} />
        {t('pending_title', { count: items.length })}
      </h2>
      <ul className="flex flex-col gap-3">
        {items.map((p) => (
          <li key={p.event_id} className="rounded-md border border-amber-200 bg-white p-3">
            <button type="button" className="text-left w-full mb-2" onClick={() => onOpen(p.event_id, p.start)}>
              <span className="block text-sm font-medium text-stone-900">{p.title}</span>
              <span className="block text-xs text-stone-500">
                {p.all_day ? formatDate(p.start) : formatDateTime(p.start)}
                {p.series && ` · ${t('series')}`}
                {p.requested_by_name && ` · ${t('requested_by', { name: p.requested_by_name })}`}
              </span>
            </button>
            <ConfirmationAnswer eventId={p.event_id} onDone={onChanged} onError={onError} />
          </li>
        ))}
      </ul>
    </Card>
  );
};
