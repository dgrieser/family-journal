import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, X } from 'lucide-react';
import { Button, IconButton, Input } from '../../../ui';
import { cn } from '../../../lib/cn';
import type { Hours } from '../types';

interface Rule {
  days: number[];
  ranges: { opens: string; closes: string; note?: string }[];
}

/** Groups rows of one kind into rules: weekdays that share the same time ranges. */
const toRules = (rows: Hours[]): Rule[] => {
  const byDay = new Map<number, Rule['ranges']>();
  for (const h of rows) {
    const list = byDay.get(h.weekday) ?? [];
    list.push({ opens: h.opens, closes: h.closes, note: h.note });
    byDay.set(h.weekday, list);
  }
  const rules: Rule[] = [];
  for (const [day, ranges] of [...byDay.entries()].sort((a, b) => a[0] - b[0])) {
    ranges.sort((a, b) => a.opens.localeCompare(b.opens));
    const key = JSON.stringify(ranges);
    const rule = rules.find((r) => JSON.stringify(r.ranges) === key);
    if (rule) rule.days.push(day);
    else rules.push({ days: [day], ranges });
  }
  return rules;
};

const toRows = (rules: Rule[], kind: Hours['kind']): Hours[] =>
  rules.flatMap((r) => r.days.flatMap((d) => r.ranges.filter((x) => x.opens && x.closes).map((x) => ({ kind, weekday: d, opens: x.opens, closes: x.closes, note: x.note ?? '' }))));

/**
 * Editor for phone or opening hours: weekday chips plus one or more time ranges per
 * group of days (several ranges for lunch breaks).
 */
export const HoursEditor = ({ kind, value, onChange }: { kind: Hours['kind']; value: Hours[]; onChange: (rows: Hours[]) => void }) => {
  const { t } = useTranslation('campaigns');
  const dayNames = t('weekdays_short').split(',');
  const [rules, setRules] = useState<Rule[]>(() => toRules(value.filter((h) => h.kind === kind)));

  const update = (next: Rule[]) => {
    setRules(next);
    onChange([...value.filter((h) => h.kind !== kind), ...toRows(next, kind)]);
  };
  const patchRule = (i: number, patch: Partial<Rule>) => update(rules.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const usedDays = new Set(rules.flatMap((r) => r.days));

  const addRule = () => {
    const free = [1, 2, 3, 4, 5].filter((d) => !usedDays.has(d));
    const days = free.length ? free : [1, 2, 3, 4, 5, 6, 7].filter((d) => !usedDays.has(d)).slice(0, 1);
    update([...rules, { days, ranges: [{ opens: '08:00', closes: kind === 'phone' ? '10:00' : '12:00' }] }]);
  };

  return (
    <div className="space-y-3">
      {rules.map((rule, i) => (
        <div key={i} className="rounded-md border border-stone-200 p-3 space-y-2">
          <div className="flex items-start justify-between gap-2">
            <div className="flex flex-wrap gap-1.5">
              {dayNames.map((name, idx) => {
                const day = idx + 1;
                const active = rule.days.includes(day);
                return (
                  <button
                    key={day}
                    type="button"
                    aria-pressed={active}
                    onClick={() => patchRule(i, { days: active ? rule.days.filter((d) => d !== day) : [...rule.days, day].sort() })}
                    className={cn(
                      'h-9 min-w-9 px-2 rounded-full text-xs font-medium border transition-colors',
                      active ? 'bg-violet-600 border-violet-600 text-white' : 'bg-white border-stone-200 text-stone-600',
                    )}
                  >
                    {name}
                  </button>
                );
              })}
            </div>
            <IconButton label={t('hours_remove_rule')} onClick={() => update(rules.filter((_, j) => j !== i))}>
              <X size={16} />
            </IconButton>
          </div>
          {rule.ranges.map((range, ri) => (
            <div key={ri} className="flex items-center gap-2">
              <Input
                type="time"
                className="w-28"
                value={range.opens}
                aria-label={t('hours_opens')}
                onChange={(e) => patchRule(i, { ranges: rule.ranges.map((x, k) => (k === ri ? { ...x, opens: e.target.value } : x)) })}
              />
              <span className="text-stone-400">–</span>
              <Input
                type="time"
                className="w-28"
                value={range.closes}
                aria-label={t('hours_closes')}
                onChange={(e) => patchRule(i, { ranges: rule.ranges.map((x, k) => (k === ri ? { ...x, closes: e.target.value } : x)) })}
              />
              {rule.ranges.length > 1 && (
                <IconButton label={t('hours_remove_range')} onClick={() => patchRule(i, { ranges: rule.ranges.filter((_, k) => k !== ri) })}>
                  <X size={15} />
                </IconButton>
              )}
            </div>
          ))}
          <Button
            variant="ghost"
            size="sm"
            icon={<Plus size={14} />}
            onClick={() => {
              const last = rule.ranges[rule.ranges.length - 1];
              patchRule(i, { ranges: [...rule.ranges, { opens: last?.closes && last.closes < '14:00' ? '14:00' : '', closes: last?.closes && last.closes < '14:00' ? '16:00' : '' }] });
            }}
          >
            {t('hours_add_range')}
          </Button>
        </div>
      ))}
      <Button variant="secondary" size="sm" icon={<Plus size={14} />} onClick={addRule}>
        {rules.length ? t('hours_add_rule_more') : t('hours_add_rule')}
      </Button>
    </div>
  );
};
