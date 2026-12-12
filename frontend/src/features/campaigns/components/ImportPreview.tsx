import { useTranslation } from 'react-i18next';
import { AlertTriangle, Copy } from 'lucide-react';
import { Badge, Select } from '../../../ui';
import { cn } from '../../../lib/cn';
import type { ImportRow } from '../types';
import type { ImportChoice } from '../importChoices';
import { addressLine, summarizeHours, websiteLabel } from '../utils';

/** Preview of parsed contacts with errors, warnings and duplicate hints. */
export const ImportPreview = ({ rows, choices, onChoice }: { rows: ImportRow[]; choices: Record<number, ImportChoice>; onChoice: (line: number, c: ImportChoice) => void }) => {
  const { t } = useTranslation('campaigns');
  const dayNames = t('weekdays_short').split(',');
  return (
    <ul className="space-y-2">
      {rows.map((r) => {
        const choice = choices[r.line] ?? { action: 'create' };
        const value = choice.action === 'existing' ? `existing:${choice.contactId}` : choice.action;
        const hours = summarizeHours(r.contact.hours, 'phone', dayNames);
        return (
          <li key={r.line} className={cn('rounded-md border p-3 text-sm', r.errors.length ? 'border-red-200 bg-red-50/50' : choice.action === 'skip' ? 'border-stone-200 opacity-60' : 'border-stone-200')}>
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="font-medium text-stone-900 break-words">{r.contact.name || <span className="text-stone-400">{t('import_no_name')}</span>}</div>
                <div className="text-xs text-stone-500 break-words">
                  {[r.contact.specialty, r.contact.phones.map((p) => p.number).join(', '), r.contact.website && websiteLabel(r.contact.website), addressLine(r.contact)].filter(Boolean).join(' · ')}
                </div>
                {hours && <div className="text-xs text-stone-500">{t('hours_phone')}: {hours}</div>}
              </div>
              <span className="text-xs text-stone-400 shrink-0">#{r.line}</span>
            </div>
            {r.errors.map((e) => (
              <div key={e} className="mt-1 text-xs text-red-700">
                {e}
              </div>
            ))}
            {r.warnings.map((w) => (
              <div key={w} className="mt-1 text-xs text-amber-700 flex items-center gap-1">
                <AlertTriangle size={12} /> {w}
              </div>
            ))}
            {r.duplicates.length > 0 && (
              <div className="mt-2 flex flex-wrap gap-1.5">
                {r.duplicates.map((d, i) => (
                  <Badge key={i} tone="amber">
                    <Copy size={11} />
                    {d.line ? t('dup_line', { line: d.line, name: d.name }) : d.name} · {t(`dup_reason_${d.reason}`)}
                    {d.in_campaign && ` · ${t('dup_in_campaign')}`}
                  </Badge>
                ))}
              </div>
            )}
            {!r.errors.length && (
              <Select
                className="mt-2"
                value={value}
                aria-label={t('import_action')}
                onChange={(e) => {
                  const v = e.target.value;
                  if (v.startsWith('existing:')) onChoice(r.line, { action: 'existing', contactId: Number(v.slice(9)) });
                  else onChoice(r.line, { action: v as 'create' | 'skip' });
                }}
              >
                <option value="create">{t('import_action_create')}</option>
                {r.duplicates
                  .filter((d) => d.contact_id)
                  .map((d) => (
                    <option key={d.contact_id} value={`existing:${d.contact_id}`}>
                      {t('import_action_existing', { name: d.name })}
                    </option>
                  ))}
                <option value="skip">{t('import_action_skip')}</option>
              </Select>
            )}
          </li>
        );
      })}
    </ul>
  );
};
