import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Paperclip, Plus, Receipt, Repeat, Tags } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, Select, Spinner } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { formatDate, formatMoney } from '../../lib/format';
import { userName, type FamilyMember } from '../../types';
import { extractError } from '../../utils/apiError';
import { CategoriesModal } from './CategoriesModal';
import { ExpenseForm } from './ExpenseForm';
import type { Category, Expense } from './types';
import { categoryLabel } from './utils';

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
  const list = useAsync(
    () =>
      api
        .get<Expense[]>('/expenses', {
          params: { from: from || undefined, to: to || undefined, category_id: categoryId ?? undefined, person_id: personId ?? undefined, paid_by: paidBy ?? undefined },
        })
        .then((r) => r.data),
    [from, to, categoryId, personId, paidBy],
  );
  const expenses = list.data ?? [];
  const total = expenses.reduce((a, e) => a + (e.currency === expenses[0]?.currency ? e.amount_cents : 0), 0);

  const doRemove = async () => {
    if (!remove) return;
    try {
      await api.delete(`/expenses/${remove.id}`);
      setForm(null);
      void list.reload();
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
            {t('expense_count', { count: expenses.length })} · {t('sum')}: <span className="font-semibold text-stone-800">{formatMoney(total, expenses[0]?.currency)}</span>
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
                        <span>{formatDate(e.spent_on + 'T12:00:00Z')}</span>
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
            void list.reload();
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
            void list.reload();
          }}
        />
      )}
      <ConfirmDialog open={!!remove} title={t('delete_expense')} body={remove?.title} onCancel={() => setRemove(null)} onConfirm={doRemove} />
    </div>
  );
};
