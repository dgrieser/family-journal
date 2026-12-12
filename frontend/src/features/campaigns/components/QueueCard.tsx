import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ClipboardCheck, Globe, Mail, MapPin, Phone, StickyNote } from 'lucide-react';
import { Badge, Button } from '../../../ui';
import { cn } from '../../../lib/cn';
import { formatDateTime } from '../../../lib/format';
import type { QueueItem } from '../types';
import { addressLine, mailtoHref, mapsHref, primaryPhone, summarizeHours, telHref, websiteHref, websiteLabel, whenText } from '../utils';
import { EntryStatusBadge, PriorityBadge, ReachBadge } from './Badges';

export interface QueueCardActions {
  /** The user tapped "call" with this number (the tel: link opens as well). */
  onCall: (item: QueueItem, number: string) => void;
  /** The user tapped "email" with this address (the mailto: link opens as well). */
  onEmail: (item: QueueItem, email: string) => void;
  onRecord: (item: QueueItem) => void;
  onOpen: (item: QueueItem) => void;
}

/**
 * Card of one queue entry. "focus" shows the large version for the next contact to
 * call, otherwise a compact row.
 */
export const QueueCard = ({ item, focus, canWrite, mailSubject, mailBody, actions }: { item: QueueItem; focus: boolean; canWrite: boolean; mailSubject: string; mailBody: string; actions: QueueCardActions }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const c = item.contact;
  const [number, setNumber] = useState(primaryPhone(c));
  const email = c.emails[0]?.email ?? '';
  const address = addressLine(c);
  const dayNames = t('weekdays_short').split(',');
  const future = item.group === 'future';

  const header = (
    <div className="flex items-start justify-between gap-3">
      <button type="button" className="min-w-0 text-left" onClick={() => actions.onOpen(item)}>
        <div className={cn('font-semibold text-stone-900 break-words', focus ? 'text-xl leading-tight' : 'text-base')}>{c.name}</div>
        <div className="text-sm text-stone-500 break-words">{[c.specialty, c.city].filter(Boolean).join(' · ')}</div>
      </button>
      <div className="flex flex-col items-end gap-1 shrink-0">
        <EntryStatusBadge status={item.status} />
        <PriorityBadge priority={item.priority} />
      </div>
    </div>
  );

  const meta = (
    <div className="flex flex-wrap items-center gap-1.5 text-xs text-stone-500">
      {item.due && item.next_action_at && <Badge tone="red">{t('due_since', { when: whenText(item.next_action_at, tc('today')) })}</Badge>}
      {future && item.next_action_at && <Badge tone="blue">{t('next_action_at', { when: whenText(item.next_action_at, tc('today')) })}</Badge>}
      {c.phones.length > 0 && <ReachBadge item={item} />}
      {item.hours_today.length > 0 && <span>{t('hours_today', { hours: item.hours_today.join(', ') })}</span>}
      <span>{t('attempts_count', { count: item.attempts })}</span>
    </div>
  );

  if (!focus) {
    return (
      <div className={cn('rounded-lg border border-stone-200 bg-white p-3 space-y-2', future && 'opacity-60')}>
        {header}
        {meta}
        <div className="flex gap-2">
          {number && (
            <a href={telHref(number)} onClick={() => actions.onCall(item, number)} className="inline-flex items-center justify-center gap-1.5 rounded-md bg-emerald-600 text-white text-sm font-medium px-3 h-10 flex-1">
              <Phone size={15} /> {t('call')}
            </a>
          )}
          {canWrite && (
            <Button variant="secondary" className="h-10 flex-1" icon={<ClipboardCheck size={15} />} onClick={() => actions.onRecord(item)}>
              {t('record_result_short')}
            </Button>
          )}
        </div>
      </div>
    );
  }

  const phoneHours = summarizeHours(c.hours, 'phone', dayNames);
  return (
    <div className="rounded-xl border-2 border-violet-200 bg-white p-4 space-y-3 shadow-sm">
      {header}
      {meta}
      {item.last_attempt && (
        <div className="text-xs text-stone-600 bg-stone-50 rounded-md px-2.5 py-2">
          <span className="font-medium">{t('last_attempt')}:</span> {formatDateTime(item.last_attempt.occurred_at)} · {t(`outcome_${item.last_attempt.outcome}`)}
          {item.last_attempt.spoken_with && ` · ${item.last_attempt.spoken_with}`}
          {item.last_attempt.notes && <div className="mt-0.5 text-stone-500 line-clamp-2">{item.last_attempt.notes}</div>}
        </div>
      )}
      {item.note && (
        <div className="text-xs text-amber-800 bg-amber-50 rounded-md px-2.5 py-2 flex gap-1.5">
          <StickyNote size={13} className="shrink-0 mt-0.5" /> <span className="whitespace-pre-line">{item.note}</span>
        </div>
      )}
      {phoneHours && <div className="text-xs text-stone-500">{t('hours_phone')}: {phoneHours}</div>}

      {number ? (
        <a
          href={telHref(number)}
          onClick={() => actions.onCall(item, number)}
          className="flex items-center justify-center gap-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white text-lg font-semibold h-14 w-full"
        >
          <Phone size={22} /> {t('call')} <span className="font-normal text-base opacity-90 truncate">{number}</span>
        </a>
      ) : (
        <div className="text-sm text-stone-500 text-center py-2">{t('no_phone')}</div>
      )}
      {c.phones.length > 1 && (
        <div className="flex flex-wrap gap-1.5">
          {c.phones.map((p) => (
            <button
              key={p.id ?? p.number}
              type="button"
              aria-pressed={number === p.number}
              onClick={() => setNumber(p.number)}
              className={cn('h-9 px-3 rounded-full border text-xs', number === p.number ? 'border-emerald-500 bg-emerald-50 text-emerald-800' : 'border-stone-200 text-stone-600')}
            >
              {p.label ? `${p.label}: ` : ''}
              {p.number}
            </button>
          ))}
        </div>
      )}
      <div className="grid grid-cols-3 gap-2">
        {email ? (
          <a href={mailtoHref(email, mailSubject, mailBody)} onClick={() => actions.onEmail(item, email)} className="flex flex-col items-center justify-center gap-0.5 rounded-md border border-stone-200 h-14 text-xs text-stone-700">
            <Mail size={18} /> {t('email')}
          </a>
        ) : (
          <span className="flex flex-col items-center justify-center gap-0.5 rounded-md border border-stone-100 h-14 text-xs text-stone-300">
            <Mail size={18} /> {t('email')}
          </span>
        )}
        {c.website ? (
          <a href={websiteHref(c.website)} target="_blank" rel="noopener noreferrer" className="flex flex-col items-center justify-center gap-0.5 rounded-md border border-stone-200 h-14 text-xs text-stone-700 min-w-0 px-1">
            <Globe size={18} /> <span className="truncate max-w-full">{websiteLabel(c.website)}</span>
          </a>
        ) : (
          <span className="flex flex-col items-center justify-center gap-0.5 rounded-md border border-stone-100 h-14 text-xs text-stone-300">
            <Globe size={18} /> {t('website')}
          </span>
        )}
        {address ? (
          <a href={mapsHref(c)} target="_blank" rel="noopener noreferrer" className="flex flex-col items-center justify-center gap-0.5 rounded-md border border-stone-200 h-14 text-xs text-stone-700">
            <MapPin size={18} /> {t('map')}
          </a>
        ) : (
          <span className="flex flex-col items-center justify-center gap-0.5 rounded-md border border-stone-100 h-14 text-xs text-stone-300">
            <MapPin size={18} /> {t('map')}
          </span>
        )}
      </div>
      {canWrite && (
        <Button variant="primary" size="lg" className="w-full" icon={<ClipboardCheck size={18} />} onClick={() => actions.onRecord(item)}>
          {t('record_result')}
        </Button>
      )}
    </div>
  );
};
