import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import api from '../../api';
import { Alert, Card, Field, Input, SectionTitle, Select, Spinner, Tabs } from '../../ui';
import { ExportButtons } from '../../components/ExportButtons';
import { useAsync } from '../../lib/useAsync';
import { formatMoney, todayISO } from '../../lib/format';
import { cn } from '../../lib/cn';
import i18n from '../../i18n';
import type { Report } from './types';
import { categoryLabel } from './utils';

type Preset = 'this_year' | 'last_12' | 'this_month' | 'last_year' | 'custom';
type Group = 'category' | 'child' | 'payer';

const pad = (n: number) => String(n).padStart(2, '0');

/** from/to (YYYY-MM-DD) of a preset relative to today in the family timezone. */
const presetRange = (preset: Preset, today: string): [string, string] => {
  const [y, m] = today.split('-').map(Number);
  switch (preset) {
    case 'last_12': {
      const start = new Date(Date.UTC(y, m - 12, 1));
      return [`${start.getUTCFullYear()}-${pad(start.getUTCMonth() + 1)}-01`, today];
    }
    case 'this_month':
      return [`${y}-${pad(m)}-01`, today];
    case 'last_year':
      return [`${y - 1}-01-01`, `${y - 1}-12-31`];
    default:
      return [`${y}-01-01`, today];
  }
};

const monthLabel = (key: string) => {
  const [y, m] = key.split('-').map(Number);
  return new Intl.DateTimeFormat(i18n.language === 'en' ? 'en-GB' : 'de-DE', { month: 'short', year: '2-digit', timeZone: 'UTC' }).format(new Date(Date.UTC(y, m - 1, 15)));
};

const BAR = '#7c3aed';

export const ReportTab = () => {
  const { t } = useTranslation('finances');
  const { t: tc } = useTranslation('common');
  const [preset, setPreset] = useState<Preset>('this_year');
  const [custom, setCustom] = useState<[string, string]>(() => presetRange('this_year', todayISO()));
  const [mode, setMode] = useState<'total' | 'own'>('total');
  const [group, setGroup] = useState<Group>('category');
  const [from, to] = preset === 'custom' ? custom : presetRange(preset, todayISO());
  const monthly = useAsync(() => api.get<Report>('/finances/report', { params: { from, to, group: 'month', mode } }).then((r) => r.data), [from, to, mode]);
  const breakdown = useAsync(() => api.get<Report>('/finances/report', { params: { from, to, group, mode } }).then((r) => r.data), [from, to, mode, group]);
  const currency = monthly.data?.currency;
  const money = (c: number) => formatMoney(c, currency);
  const maxGroup = Math.max(1, ...(breakdown.data?.groups ?? []).map((g) => g.amount_cents));
  const groupLabel = (key: string, label: string, defaultKey: string | null) => {
    if (key === 'none') return t(`none_${group}`);
    return group === 'category' ? categoryLabel(t, defaultKey, label) : label;
  };

  return (
    <div className="space-y-4">
      <Card>
        <div className="grid grid-cols-2 md:grid-cols-4 gap-3 items-end">
          <Field label={t('period')} className="col-span-2 md:col-span-1">
            <Select value={preset} onChange={(e) => setPreset(e.target.value as Preset)}>
              {(['this_year', 'last_12', 'this_month', 'last_year', 'custom'] as const).map((p) => (
                <option key={p} value={p}>
                  {t(`preset_${p}`)}
                </option>
              ))}
            </Select>
          </Field>
          {preset === 'custom' && (
            <>
              <Field label={tc('from')}>
                <Input type="date" value={custom[0]} onChange={(e) => setCustom([e.target.value, custom[1]])} />
              </Field>
              <Field label={tc('to')}>
                <Input type="date" value={custom[1]} onChange={(e) => setCustom([custom[0], e.target.value])} />
              </Field>
            </>
          )}
          <div className="col-span-2 md:col-span-1 grid grid-cols-2 gap-1 rounded-lg bg-stone-100 p-1" role="radiogroup" aria-label={t('mode')}>
            {(['total', 'own'] as const).map((m) => (
              <button
                key={m}
                type="button"
                role="radio"
                aria-checked={mode === m}
                onClick={() => setMode(m)}
                className={cn('rounded-md px-2 py-2 text-sm font-medium', mode === m ? 'bg-white text-violet-700 shadow-sm' : 'text-stone-600')}
              >
                {t(`mode_${m}`)}
              </button>
            ))}
          </div>
        </div>
        <div className="mt-3 flex flex-wrap gap-2">
          <ExportButtons pdfPath="/finances/export.pdf" csvPath="/finances/export.csv" params={{ from, to }} />
        </div>
      </Card>

      {monthly.error && <Alert tone="error">{monthly.error}</Alert>}
      {monthly.loading && !monthly.data ? (
        <Spinner />
      ) : (
        monthly.data && (
          <>
            <Card>
              <div className="flex flex-wrap items-baseline justify-between gap-2 mb-3">
                <SectionTitle>{mode === 'own' ? t('chart_own') : t('chart_total')}</SectionTitle>
                <div className="text-lg font-semibold tabular-nums">{money(monthly.data.total_cents)}</div>
              </div>
              {monthly.data.other_currency_count > 0 && <p className="text-xs text-stone-500 mb-2">{t('other_currency', { count: monthly.data.other_currency_count })}</p>}
              <div className="h-60 -ml-2">
                <ResponsiveContainer width="100%" height="100%">
                  <BarChart data={monthly.data.groups.map((g) => ({ name: monthLabel(g.key), amount: g.amount_cents, count: g.count }))} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                    <CartesianGrid vertical={false} stroke="#e7e5e4" />
                    <XAxis dataKey="name" tickLine={false} axisLine={{ stroke: '#d6d3d1' }} tick={{ fontSize: 11, fill: '#78716c' }} interval="preserveStartEnd" />
                    <YAxis tickLine={false} axisLine={false} width={64} tick={{ fontSize: 11, fill: '#78716c' }} tickFormatter={(v: number) => formatMoney(v, currency).replace(/[,.]00(?=\D*$)/, '')} />
                    <Tooltip
                      cursor={{ fill: '#f5f5f4' }}
                      formatter={(v: number) => [money(v), mode === 'own' ? t('mode_own') : t('mode_total')]}
                      contentStyle={{ borderRadius: 8, borderColor: '#e7e5e4', fontSize: 13 }}
                    />
                    <Bar dataKey="amount" fill={BAR} radius={[4, 4, 0, 0]} maxBarSize={36} />
                  </BarChart>
                </ResponsiveContainer>
              </div>
            </Card>

            <Card>
              <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
                <SectionTitle>{t('breakdown')}</SectionTitle>
                <Tabs
                  value={group}
                  onChange={setGroup}
                  items={(['category', 'child', 'payer'] as const).map((g) => ({ value: g, label: t(`group_${g}`) }))}
                />
              </div>
              {breakdown.loading && !breakdown.data ? (
                <Spinner />
              ) : (breakdown.data?.groups ?? []).length === 0 ? (
                <p className="text-sm text-stone-500">{t('no_data')}</p>
              ) : (
                <ul className="space-y-2.5">
                  {(breakdown.data?.groups ?? []).map((g) => (
                    <li key={g.key} title={`${g.count}×`}>
                      <div className="flex justify-between gap-2 text-sm">
                        <span className="truncate text-stone-700">{groupLabel(g.key, g.label, g.default_key)}</span>
                        <span className="tabular-nums font-medium text-stone-900">{money(g.amount_cents)}</span>
                      </div>
                      <div className="mt-1 h-2 rounded-full bg-stone-100 overflow-hidden" aria-hidden>
                        <div className="h-full rounded-full" style={{ width: `${(g.amount_cents / maxGroup) * 100}%`, background: BAR }} />
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </Card>

            <div>
              <SectionTitle>{t('balance')}</SectionTitle>
              <p className="text-xs text-stone-500 mb-3">{t('balance_hint')}</p>
              <div className="grid sm:grid-cols-2 gap-3">
                {monthly.data.balance.map((b) => (
                  <Card key={b.user_id}>
                    <div className="font-medium text-stone-900 truncate">{b.name}</div>
                    <dl className="mt-2 grid grid-cols-3 gap-2 text-xs">
                      <div>
                        <dt className="text-stone-500">{t('paid')}</dt>
                        <dd className="text-sm font-semibold tabular-nums">{money(b.paid_cents)}</dd>
                      </div>
                      <div>
                        <dt className="text-stone-500">{t('share')}</dt>
                        <dd className="text-sm font-semibold tabular-nums">{money(b.share_cents)}</dd>
                      </div>
                      <div>
                        <dt className="text-stone-500">{t('saldo')}</dt>
                        <dd className={cn('text-sm font-semibold tabular-nums', b.balance_cents > 0 ? 'text-emerald-700' : b.balance_cents < 0 ? 'text-amber-700' : 'text-stone-700')}>
                          {b.balance_cents > 0 ? '+' : ''}
                          {money(b.balance_cents)}
                        </dd>
                      </div>
                    </dl>
                    <p className="mt-2 text-xs text-stone-500">
                      {b.balance_cents > 0 ? t('balance_more', { amount: money(b.balance_cents) }) : b.balance_cents < 0 ? t('balance_less', { amount: money(-b.balance_cents) }) : t('balance_even')}
                    </p>
                  </Card>
                ))}
              </div>
            </div>
          </>
        )
      )}
    </div>
  );
};
