import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Paperclip, Plus, Receipt, Repeat, Tags } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Select, Spinner } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { formatDateOnly, formatMoney } from '../../lib/format';
import { userName, type FamilyMember } from '../../types';
import { extractError } from '../../utils/apiError';
import { CategoriesModal } from './CategoriesModal';
import { ExpenseForm } from './ExpenseForm';
import type { Category, Expense, ExpenseList } from './types';
import { categoryLabel } from './utils';

/** Expenses per request; further pages load on demand. */
const PAGE_SIZE = 100;

export const ExpensesTab = ({ categories, members, reloadCategories }: { categories: Category[]; members: FamilyMember[]; reloadCategories: () => void }) => {
  const { t } = useTranslation('finances');
  const { t: tc } = useTranslation('common');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [categoryId, setCategoryId] = useState<number | null>(null);
  const [personId, setPersonId] = useState<number | null>(null);
  const [paidBy, setPaidBy] = useState<number | null>(null);
  const [form, setForm] = useState<{ expense: Expense | null } | null>(null);
  const [remove, setRemove] = useState<Expense | null>(null);
  const [categoriesOpen, setCategoriesOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const filterKey = JSON.stringify([from, to, categoryId, personId, paidBy]);
  const fetchPage = (offset: number) =>
    api
      .get<ExpenseList>('/expenses', {
        params: {
          paged: true,
          offset,
          limit: PAGE_SIZE,
          from: from || undefined,
          to: to || undefined,
          category_id: categoryId ?? undefined,
          person_id: personId ?? undefined,
          paid_by: paidBy ?? undefined,
        },
      })
      .then((r) => r.data);
  const list = useAsync(() => fetchPage(0), [from, to, categoryId, personId, paidBy]);
  // Pages loaded with "load more" belong to one filter and the first page they follow.
  const [more, setMore] = useState<{ key: string; base: ExpenseList; items: Expense[]; page: ExpenseList } | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const first = list.data;
  const extra = more && first && more.key === filterKey && more.base === first ? more : null;
  const expenses = [...(first?.items ?? []), ...(extra?.items ?? [])];
  const latest = extra?.page ?? first;
  const totalCount = latest?.total_count ?? 0;
  const totals = latest?.totals ?? [];
  const hasMore = latest?.has_more ?? false;

  const loadMore = async () => {
    if (!first || loadingMore) return;
    const key = filterKey;
    setLoadingMore(true);
    try {
      const page = await fetchPage(expenses.length);
      setMore((m) => {
        const prev = m && m.key === key && m.base === first ? m.items : [];
        const seen = new Set([...first.items, ...prev].map((e) => e.id));
        return { key, base: first, items: [...prev, ...page.items.filter((e) => !seen.has(e.id))], page };
      });
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setLoadingMore(false);
    }
  };
  const reload = () => {
    setMore(null);
    void list.reload();
  };

  const doRemove = async () => {
    if (!remove) return;
    try {
      await api.delete(`/expenses/${remove.id}`);
      setForm(null);
      reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
    setRemove(null);
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap gap-2">
        <Button icon={<Plus size={15} />} onClick={() => setForm({ expense: null })}>
          {t('new_expense')}
        </Button>
        <Button variant="secondary" icon={<Tags size={15} />} onClick={() => setCategoriesOpen(true)}>
          {t('categories')}
        </Button>
      </div>
      <Card>
        <div className="grid grid-cols-2 md:grid-cols-5 gap-3">
          <Field label={tc('from')}>
            <Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={tc('to')}>
            <Input type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          </Field>
          <Field label={tc('category')}>
            <Select value={categoryId ?? ''} onChange={(e) => setCategoryId(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{tc('all')}</option>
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
          <Field label={t('paid_by')} className="col-span-2 md:col-span-1">
            <Select value={paidBy ?? ''} onChange={(e) => setPaidBy(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{tc('all')}</option>
              {members.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {userName(m)}
                </option>
              ))}
            </Select>
          </Field>
        </div>
      </Card>
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {list.loading && !list.data ? (
        <Spinner />
      ) : list.error ? (
        <Alert tone="error">{list.error}</Alert>
      ) : expenses.length === 0 ? (
        <EmptyState
          icon={<Receipt size={32} />}
          title={t('empty_expenses')}
          action={
            <Button icon={<Plus size={15} />} onClick={() => setForm({ expense: null })}>
              {t('new_expense')}
            </Button>
          }
        >
          {t('empty_expenses_hint')}
        </EmptyState>
      ) : (
        <>
          <p className="text-sm text-stone-500">
            {t('expense_count', { count: totalCount })} · {t('sum')}:{' '}
            {totals.map((c, i) => (
              <span key={c.currency}>
                {i > 0 && ' · '}
                <span className="font-semibold text-stone-800">{formatMoney(c.amount_cents, c.currency)}</span>
                {totals.length > 1 && <> ({t('expense_count', { count: c.count })})</>}
              </span>
            ))}
            {expenses.length < totalCount && <> · {t('showing_x_of_y', { shown: expenses.length, total: totalCount })}</>}
          </p>
          <Card padded={false}>
            <ul className="divide-y divide-stone-100">
              {expenses.map((e) => (
                <li key={e.id}>
                  <button type="button" onClick={() => setForm({ expense: e })} className="w-full text-left px-4 py-3 flex items-start gap-3 hover:bg-stone-50">
                    <div className="flex-1 min-w-0">
                      <div className="flex items-center gap-1.5 text-sm font-medium text-stone-900">
                        <span className="truncate">{e.title}</span>
                        {e.receipt_file_id && <Paperclip size={13} className="text-stone-400 flex-shrink-0" aria-label={t('receipt')} />}
                        {e.plan_id && <Repeat size={13} className="text-stone-400 flex-shrink-0" aria-label={t('tab_plans')} />}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-stone-500">
                        <span>{formatDateOnly(e.spent_on)}</span>
                        {e.category_name && <Badge tone="stone">{categoryLabel(t, e.category_key, e.category_name)}</Badge>}
                        {e.person_name && <Badge tone="violet">{e.person_name}</Badge>}
                        {e.paid_by_name && <span>{t('paid_by_x', { name: e.paid_by_name })}</span>}
                        {e.split_mode !== 'equal' && <span>· {t(`split_short_${e.split_mode}`)}</span>}
                      </div>
                    </div>
                    <div className="text-sm font-semibold text-stone-900 tabular-nums whitespace-nowrap">{formatMoney(e.amount_cents, e.currency)}</div>
                  </button>
                </li>
              ))}
            </ul>
          </Card>
          {hasMore && (
            <div className="flex justify-center">
              <Button variant="secondary" loading={loadingMore} onClick={() => void loadMore()}>
                {t('load_more')}
              </Button>
            </div>
          )}
        </>
      )}
      {form && (
        <ExpenseForm
          expense={form.expense}
          categories={categories}
          members={members}
          onClose={() => setForm(null)}
          onDelete={setRemove}
          onSaved={() => {
            setForm(null);
            reload();
          }}
        />
      )}
      {categoriesOpen && (
        <CategoriesModal
          categories={categories}
          members={members}
          onClose={() => setCategoriesOpen(false)}
          onChanged={() => {
            reloadCategories();
            reload();
          }}
        />
      )}
      <ConfirmDialog open={!!remove} title={t('delete_expense')} body={remove?.title} onCancel={() => setRemove(null)} onConfirm={doRemove} />
    </div>
  );
};
