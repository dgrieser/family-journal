import { useTranslation } from 'react-i18next';
import { ArrowDownLeft, Mail, Pencil, Phone, Trash2, Users } from 'lucide-react';
import { IconButton } from '../../../ui';
import { formatDateTime } from '../../../lib/format';
import type { Attempt } from '../types';
import { EntryStatusBadge } from './Badges';

const channelIcon = (c: Attempt['channel']) => (c === 'phone' ? Phone : c === 'email' ? Mail : Users);

/** Protocol rows (attempts), optionally with the contact name. */
export const AttemptList = ({
  attempts,
  showContact,
  canChange,
  onEdit,
  onDelete,
  onContact,
}: {
  attempts: Attempt[];
  showContact: boolean;
  canChange: (a: Attempt) => boolean;
  onEdit: (a: Attempt) => void;
  onDelete: (a: Attempt) => void;
  onContact?: (a: Attempt) => void;
}) => {
  const { t } = useTranslation('campaigns');
  return (
    <ol className="space-y-2">
      {attempts.map((a) => {
        const Icon = channelIcon(a.channel);
        return (
          <li key={a.id} className="rounded-lg border border-stone-200 bg-white p-3">
            <div className="flex items-start gap-3">
              <span className="mt-0.5 h-8 w-8 rounded-full bg-stone-100 text-stone-500 flex items-center justify-center shrink-0">
                {a.direction === 'inbound' ? <ArrowDownLeft size={15} /> : <Icon size={15} />}
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                  <span className="font-medium text-stone-900">{t(`outcome_${a.outcome}`)}</span>
                  {a.new_status && <EntryStatusBadge status={a.new_status} />}
                  {a.edited && <span className="text-xs text-stone-400">{t('edited')}</span>}
                </div>
                {showContact &&
                  (onContact ? (
                    <button type="button" className="text-sm text-violet-700 text-left break-words" onClick={() => onContact(a)}>
                      {a.contact_name}
                    </button>
                  ) : (
                    <div className="text-sm text-stone-700 break-words">{a.contact_name}</div>
                  ))}
                <div className="text-xs text-stone-500 break-words">
                  {[formatDateTime(a.occurred_at), t(`channel_${a.channel}`), a.used_value, a.spoken_with && t('spoken_with_short', { name: a.spoken_with }), a.duration_minutes ? t('minutes', { count: a.duration_minutes }) : '', a.author_name]
                    .filter(Boolean)
                    .join(' · ')}
                </div>
                {a.notes && <p className="mt-1 text-sm text-stone-700 whitespace-pre-line break-words">{a.notes}</p>}
              </div>
              {canChange(a) && (
                <div className="flex shrink-0">
                  <IconButton label={t('attempt_edit')} className="p-2" onClick={() => onEdit(a)}>
                    <Pencil size={15} />
                  </IconButton>
                  <IconButton label={t('attempt_delete')} className="p-2" onClick={() => onDelete(a)}>
                    <Trash2 size={15} />
                  </IconButton>
                </div>
              )}
            </div>
          </li>
        );
      })}
    </ol>
  );
};
