import { useTranslation } from 'react-i18next';
import { Input } from '../../ui';
import { cn } from '../../lib/cn';
import { useAuthStore } from '../../store';
import { userName, type FamilyMember } from '../../types';
import type { SplitMode } from './types';
import { sharesFromPercent, type SplitValue } from './split';

/** Split selector: equal, custom percentages or only the payer. */
export const SplitEditor = ({ value, onChange, members, payerId }: { value: SplitValue; onChange: (v: SplitValue) => void; members: FamilyMember[]; payerId: number | null }) => {
  const { t } = useTranslation('finances');
  const me = useAuthStore((s) => s.user?.id);
  const payer = members.find((m) => m.user_id === payerId);
  const shares = sharesFromPercent(value.percent, members);
  const sum = shares ? shares.reduce((a, s) => a + s.basis_points, 0) : NaN;
  const modes: { mode: SplitMode; label: string }[] = [
    { mode: 'equal', label: t('split_equal') },
    { mode: 'custom', label: t('split_custom') },
    { mode: 'full_self', label: payerId === me || !payer ? t('split_full_self_me') : t('split_full_self_other', { name: userName(payer) }) },
  ];
  const setMode = (mode: SplitMode) => {
    if (mode === 'custom' && Object.keys(value.percent).length === 0 && members.length > 0) {
      const even = Math.floor(10000 / members.length);
      const percent: Record<number, string> = {};
      members.forEach((m, i) => (percent[m.user_id] = String((i === 0 ? 10000 - even * (members.length - 1) : even) / 100)));
      onChange({ mode, percent });
      return;
    }
    onChange({ ...value, mode });
  };
  return (
    <div className="space-y-3">
      <div className="grid grid-cols-3 gap-1 rounded-lg bg-stone-100 p-1" role="radiogroup" aria-label={t('split')}>
        {modes.map((m) => (
          <button
            key={m.mode}
            type="button"
            role="radio"
            aria-checked={value.mode === m.mode}
            onClick={() => setMode(m.mode)}
            className={cn('rounded-md px-2 py-2 text-xs sm:text-sm font-medium transition-colors', value.mode === m.mode ? 'bg-white text-violet-700 shadow-sm' : 'text-stone-600 hover:text-stone-900')}
          >
            {m.label}
          </button>
        ))}
      </div>
      {value.mode === 'equal' && <p className="text-xs text-stone-500">{t('split_equal_hint', { count: members.length })}</p>}
      {value.mode === 'full_self' && <p className="text-xs text-stone-500">{t('split_full_self_hint')}</p>}
      {value.mode === 'custom' && (
        <div className="space-y-2">
          {members.map((m) => (
            <label key={m.user_id} className="flex items-center gap-3">
              <span className="flex-1 min-w-0 truncate text-sm text-stone-700">{userName(m)}</span>
              <Input
                inputMode="decimal"
                className="w-24 text-right"
                value={value.percent[m.user_id] ?? ''}
                onChange={(e) => onChange({ ...value, percent: { ...value.percent, [m.user_id]: e.target.value } })}
                aria-label={userName(m)}
              />
              <span className="text-sm text-stone-500 w-4">%</span>
            </label>
          ))}
          <p className={cn('text-xs', sum === 10000 ? 'text-emerald-700' : 'text-red-600')}>
            {t('split_sum', { sum: Number.isFinite(sum) ? (sum / 100).toLocaleString() : '?' })}
          </p>
        </div>
      )}
    </div>
  );
};
