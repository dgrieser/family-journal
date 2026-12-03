import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Repeat } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Modal, Select, Spinner, Textarea } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { useAsync } from '../../lib/useAsync';
import { familyCurrency, formatDateOnly, formatMoney, todayISO } from '../../lib/format';
import { useAuthStore } from '../../store';
import { userName, type FamilyMember } from '../../types';
import { extractError } from '../../utils/apiError';
import { SplitEditor } from './SplitEditor';
import { percentFromShares, sharesFromPercent, type SplitValue } from './split';
import type { Category, Plan } from './types';
import { amountInput, categoryLabel, parseAmount } from './utils';

const day = (iso: string) => formatDateOnly(iso);

const PlanForm = ({ plan, categories, members, onClose, onSaved }: { plan: Plan | null; categories: Category[]; members: FamilyMember[]; onClose: () => void; onSaved: () => void }) => {
  const { t, i18n } = useTranslation('finances');
  const { t: tc } = useTranslation('common');
  const me = useAuthStore((s) => s.user?.id ?? null);
  const [title, setTitle] = useState(plan?.title ?? '');
  const [amount, setAmount] = useState(plan ? amountInput(plan.amount_cents, i18n.language) : '');
  const [categoryId, setCategoryId] = useState<number | null>(plan?.category_id ?? null);
  const [personId, setPersonId] = useState<number | null>(plan?.person_id ?? null);
  const [payerId, setPayerId] = useState<number | null>(plan?.paid_by_user_id ?? me);
  const [split, setSplit] = useState<SplitValue>(plan ? { mode: plan.split_mode, percent: percentFromShares(plan.shares) } : { mode: 'equal', percent: {} });
  const [interval, setPlanInterval] = useState<Plan['interval']>(plan?.interval ?? 'monthly');
  const [everyN, setEveryN] = useState(plan?.every_n ?? 1);
  const [start, setStart] = useState(plan?.start_on ?? todayISO());
  const [end, setEnd] = useState(plan?.end_on ?? '');
  const [notes, setNotes] = useState(plan?.notes ?? '');
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const cents = parseAmount(amount);
    if (!Number.isFinite(cents) || cents <= 0) {
      setError(t('invalid_amount'));
      return;
    }
    const shares = split.mode === 'custom' ? sharesFromPercent(split.percent, members) : [];
    if (shares === null) {
      setError(t('invalid_split'));
      return;
    }
    setSaving(true);
    setError(null);
    const body = {
      title,
      amount_cents: cents,
      currency: plan?.currency ?? familyCurrency(),
      category_id: categoryId,
      person_id: personId,
      paid_by_user_id: payerId,
      split_mode: split.mode,
      shares,
      interval,
      every_n: everyN,
      start_on: start,
      end_on: end || null,
      notes,
    };
    try {
      if (plan) await api.put(`/expense-plans/${plan.id}`, body);
      else await api.post('/expense-plans', body);
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={plan ? t('edit_plan') : t('new_plan')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="plan-form" loading={saving}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="plan-form" onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={tc('title')}>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={255} placeholder={t('plan_title_placeholder')} />
        </Field>
        <div className="grid grid-cols-2 sm:grid-cols-3 gap-4">
          <Field label={t('amount')}>
            <Input inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} required placeholder="0,00" />
          </Field>
          <Field label={t('interval')}>
            <Select value={interval} onChange={(e) => setPlanInterval(e.target.value as Plan['interval'])}>
              {(['weekly', 'monthly', 'yearly'] as const).map((i) => (
                <option key={i} value={i}>
                  {t(`interval_${i}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('every_n')}>
            <Input type="number" min={1} max={52} value={everyN} onChange={(e) => setEveryN(Math.max(1, Number(e.target.value) || 1))} />
          </Field>
          <Field label={t('start_on')} hint={t('start_hint')}>
            <Input type="date" value={start} onChange={(e) => setStart(e.target.value)} required />
          </Field>
          <Field label={t('end_on')}>
            <Input type="date" value={end} onChange={(e) => setEnd(e.target.value)} />
          </Field>
          <Field label={tc('category')}>
            <Select
              value={categoryId ?? ''}
              onChange={(e) => {
                const id = e.target.value ? Number(e.target.value) : null;
                setCategoryId(id);
                // Like new expenses: a category with a default split pre-fills new plans.
                const shares = categories.find((c) => c.id === id)?.default_shares;
                if (!plan && shares?.length) setSplit({ mode: 'custom', percent: percentFromShares(shares) });
              }}
            >
              <option value="">{t('no_category')}</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {categoryLabel(t, c.key, c.name)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={tc('child')}>
            <ChildSelect value={personId} onChange={setPersonId} />
          </Field>
          <Field label={t('paid_by')}>
            <Select value={payerId ?? ''} onChange={(e) => setPayerId(e.target.value ? Number(e.target.value) : null)}>
              {members.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {userName(m)}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <Field label={t('split')}>
          <SplitEditor value={split} onChange={setSplit} members={members} payerId={payerId} />
        </Field>
        <Field label={tc('notes')}>
          <Textarea value={notes} onChange={(e) => setNotes(e.target.value)} maxLength={5000} className="min-h-[60px]" />
        </Field>
      </form>
    </Modal>
  );
};

export const PlansTab = ({ categories, members }: { categories: Category[]; members: FamilyMember[] }) => {
  const { t } = useTranslation('finances');
  const { t: tc } = useTranslation('common');
  const plans = useAsync(() => api.get<Plan[]>('/expense-plans').then((r) => r.data), []);
  const [form, setForm] = useState<{ plan: Plan | null } | null>(null);
  const [remove, setRemove] = useState<Plan | null>(null);
  const [error, setError] = useState<string | null>(null);

  const doRemove = async (deleteExpenses: boolean) => {
    if (!remove) return;
    try {
      await api.delete(`/expense-plans/${remove.id}`, { params: { delete_expenses: deleteExpenses } });
      void plans.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
    setRemove(null);
  };

  const intervalText = (p: Plan) => t(`every_${p.interval}`, { count: p.every_n });

  return (
    <div className="space-y-4">
      <div>
        <Button icon={<Plus size={15} />} onClick={() => setForm({ plan: null })}>
          {t('new_plan')}
        </Button>
      </div>
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {plans.loading && !plans.data ? (
        <Spinner />
      ) : (plans.data ?? []).length === 0 ? (
        <EmptyState
          icon={<Repeat size={32} />}
          title={t('empty_plans')}
          action={
            <Button icon={<Plus size={15} />} onClick={() => setForm({ plan: null })}>
              {t('new_plan')}
            </Button>
          }
        >
          {t('empty_plans_hint')}
        </EmptyState>
      ) : (
        <Card padded={false}>
          <ul className="divide-y divide-stone-100">
            {(plans.data ?? []).map((p) => (
              <li key={p.id} className="px-4 py-3 flex flex-col sm:flex-row sm:items-center gap-2">
                <button type="button" className="flex-1 min-w-0 text-left" onClick={() => setForm({ plan: p })}>
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-medium text-stone-900 truncate">{p.title}</span>
                    <span className="text-sm font-semibold tabular-nums">{formatMoney(p.amount_cents, p.currency)}</span>
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-stone-500">
                    <Badge tone="sky">{intervalText(p)}</Badge>
                    {p.next_run ? <span>{t('next_run', { date: day(p.next_run) })}</span> : <Badge tone="stone">{t('plan_ended')}</Badge>}
                    {p.category_name && <Badge tone="stone">{categoryLabel(t, p.category_key, p.category_name)}</Badge>}
                    {p.person_name && <Badge tone="violet">{p.person_name}</Badge>}
                    {p.paid_by_name && <span>{t('paid_by_x', { name: p.paid_by_name })}</span>}
                    <span>· {t('generated', { count: p.expense_count })}</span>
                  </div>
                </button>
                <Button size="sm" variant="ghost" onClick={() => setRemove(p)}>
                  {tc('delete')}
                </Button>
              </li>
            ))}
          </ul>
        </Card>
      )}
      {form && (
        <PlanForm
          plan={form.plan}
          categories={categories}
          members={members}
          onClose={() => setForm(null)}
          onSaved={() => {
            setForm(null);
            void plans.reload();
          }}
        />
      )}
      <Modal
        open={!!remove}
        onClose={() => setRemove(null)}
        title={t('delete_plan')}
        size="sm"
        footer={
          <>
            <Button variant="secondary" onClick={() => setRemove(null)}>
              {tc('cancel')}
            </Button>
            {(remove?.expense_count ?? 0) > 0 && (
              <Button variant="danger" onClick={() => doRemove(true)}>
                {t('delete_plan_and_expenses')}
              </Button>
            )}
            <Button onClick={() => doRemove(false)}>{(remove?.expense_count ?? 0) > 0 ? t('delete_plan_keep') : tc('delete')}</Button>
          </>
        }
      >
        <p className="text-sm text-stone-600">{(remove?.expense_count ?? 0) > 0 ? t('delete_plan_body', { count: remove?.expense_count ?? 0 }) : t('delete_plan_empty')}</p>
      </Modal>
    </div>
  );
};
