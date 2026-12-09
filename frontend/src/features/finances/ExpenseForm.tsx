import { useState, type ChangeEvent, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Camera, FileText, Sparkles, Trash2 } from 'lucide-react';
import api from '../../api';
import { Alert, Button, Field, Input, Modal, Select, Textarea } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { apiUrl } from '../../lib/download';
import { familyCurrency, todayISO } from '../../lib/format';
import { useAuthStore, useFeatures } from '../../store';
import { userName, type FamilyMember } from '../../types';
import { extractError } from '../../utils/apiError';
import { SplitEditor } from './SplitEditor';
import { percentFromShares, sharesFromPercent, type SplitValue } from './split';
import type { Category, Expense, ReceiptResult } from './types';
import { amountInput, categoryLabel, parseAmount } from './utils';

interface Props {
  expense?: Expense | null;
  categories: Category[];
  members: FamilyMember[];
  onClose: () => void;
  onSaved: () => void;
  onDelete?: (e: Expense) => void;
}

/** Add or edit an expense, with receipt upload and AI prefill. */
export const ExpenseForm = ({ expense, categories, members: activeMembers, onClose, onSaved, onDelete }: Props) => {
  const { t, i18n } = useTranslation('finances');
  // An existing expense keeps its payer and shares even if those members were
  // deactivated since; list them so the split still adds up when editing.
  const members = withFormerMembers(activeMembers, expense, t('former_member'));
  const { t: tc } = useTranslation('common');
  const me = useAuthStore((s) => s.user?.id ?? null);
  const llmEnabled = useFeatures((s) => s.features?.llm_enabled ?? false);
  const [title, setTitle] = useState(expense?.title ?? '');
  const [amount, setAmount] = useState(expense ? amountInput(expense.amount_cents, i18n.language) : '');
  const [currency, setCurrency] = useState(expense?.currency ?? familyCurrency());
  const [spentOn, setSpentOn] = useState(expense?.spent_on ?? todayISO());
  const [categoryId, setCategoryId] = useState<number | null>(expense?.category_id ?? null);
  const [personId, setPersonId] = useState<number | null>(expense?.person_id ?? null);
  const [payerId, setPayerId] = useState<number | null>(expense?.paid_by_user_id ?? me);
  // Until the split is edited, a new expense follows the category's default split
  // (equal for a category without one).
  const [editedSplit, setSplit] = useState<SplitValue | null>(
    expense ? { mode: expense.split_mode, percent: expense.split_mode === 'custom' ? percentFromShares(expense.shares) : {} } : null,
  );
  const defaultShares = categories.find((c) => c.id === categoryId)?.default_shares;
  const split: SplitValue =
    editedSplit ?? (defaultShares?.length ? { mode: 'custom', percent: percentFromShares(defaultShares) } : { mode: 'equal', percent: {} });
  const [notes, setNotes] = useState(expense?.notes ?? '');
  const [receiptId, setReceiptId] = useState<number | null>(expense?.receipt_file_id ?? null);
  const [uploading, setUploading] = useState(false);
  const [aiNote, setAiNote] = useState<{ tone: 'success' | 'warning'; text: string } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);


  const upload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploading(true);
    setError(null);
    setAiNote(null);
    try {
      const form = new FormData();
      form.append('file', file);
      const res = await api.post<ReceiptResult>('/expenses/receipt', form);
      setReceiptId(res.data.file_id);
      const s = res.data.suggestion;
      if (s) {
        if (s.merchant && !title.trim()) setTitle(s.merchant);
        if (s.total_cents > 0) setAmount(amountInput(s.total_cents, i18n.language));
        // A plan expense keeps its due date (the server refuses a change).
        if (s.date && expense?.plan_id == null) setSpentOn(s.date);
        if (s.currency) setCurrency(s.currency);
        if (s.category_id) setCategoryId(s.category_id);
        setAiNote({ tone: 'success', text: t('ai_prefilled') });
      } else if (llmEnabled && res.data.ai_error) {
        setAiNote({ tone: 'warning', text: t(`ai_error_${res.data.ai_error}`, { defaultValue: t('ai_error_failed') }) });
      }
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setUploading(false);
    }
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (uploading) return; // wait for the receipt upload, or the receipt would be lost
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
      currency,
      spent_on: spentOn,
      paid_by_user_id: payerId,
      split_mode: split.mode,
      shares,
      person_id: personId,
      category_id: categoryId,
      receipt_file_id: receiptId,
      notes,
    };
    try {
      if (expense) await api.put(`/expenses/${expense.id}`, body);
      else await api.post('/expenses', body);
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
      title={expense ? t('edit_expense') : t('new_expense')}
      footer={
        <>
          {expense && onDelete && (
            <Button variant="ghost" className="mr-auto text-red-600" icon={<Trash2 size={14} />} onClick={() => onDelete(expense)}>
              {tc('delete')}
            </Button>
          )}
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="expense-form" loading={saving} disabled={uploading}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="expense-form" onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <div className="rounded-md border border-dashed border-stone-300 bg-stone-50 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <label className="inline-flex items-center gap-2 rounded-md bg-white border border-stone-200 px-3.5 py-2 text-sm font-medium text-stone-700 cursor-pointer hover:bg-stone-50">
              <Camera size={15} />
              {receiptId ? t('receipt_replace') : t('receipt_upload')}
              <input type="file" accept="image/*,application/pdf" capture="environment" className="sr-only" onChange={upload} disabled={uploading} />
            </label>
            {uploading && <span className="text-sm text-stone-500">{llmEnabled ? t('receipt_reading') : tc('loading')}</span>}
            {receiptId && expense?.receipt_file_id === receiptId && (
              <a href={apiUrl(`/expenses/${expense.id}/receipt?inline=1`)} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-sm text-violet-700 underline">
                <FileText size={14} /> {t('receipt_show')}
              </a>
            )}
            {receiptId && expense?.receipt_file_id !== receiptId && <span className="text-sm text-emerald-700">{t('receipt_attached')}</span>}
            {receiptId && (
              <Button size="sm" variant="ghost" onClick={() => setReceiptId(null)}>
                {t('receipt_remove')}
              </Button>
            )}
          </div>
          <p className="mt-2 text-xs text-stone-500 inline-flex items-center gap-1">
            {llmEnabled && <Sparkles size={12} className="text-violet-500" />}
            {llmEnabled ? t('receipt_hint_ai') : t('receipt_hint')}
          </p>
        </div>
        {aiNote && <Alert tone={aiNote.tone}>{aiNote.text}</Alert>}
        <Field label={tc('title')}>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={255} placeholder={t('title_placeholder')} />
        </Field>
        <div className="grid grid-cols-2 sm:grid-cols-3 gap-4">
          <Field label={t('amount')} className="col-span-1">
            <Input inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} required placeholder="0,00" />
          </Field>
          <Field label={t('currency')}>
            <Input value={currency} onChange={(e) => setCurrency(e.target.value.toUpperCase())} maxLength={3} />
          </Field>
          <Field label={tc('date')} className="col-span-2 sm:col-span-1">
            <Input type="date" value={spentOn} onChange={(e) => setSpentOn(e.target.value)} required disabled={expense?.plan_id != null} />
          </Field>
          <Field label={tc('category')} className="col-span-2 sm:col-span-1">
            <Select value={categoryId ?? ''} onChange={(e) => setCategoryId(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t('no_category')}</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {categoryLabel(t, c.key, c.name)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={tc('child')} className="col-span-2 sm:col-span-1">
            <ChildSelect value={personId} onChange={setPersonId} />
          </Field>
          <Field label={t('paid_by')} className="col-span-2 sm:col-span-1">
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

const withFormerMembers = (members: FamilyMember[], expense: Expense | null | undefined, label: string): FamilyMember[] => {
  if (!expense) return members;
  const known = new Set(members.map((m) => m.user_id));
  const extra: FamilyMember[] = [];
  const add = (userId: number | null, name: string | null) => {
    if (userId == null || known.has(userId)) return;
    known.add(userId);
    extra.push({ id: -userId, family_id: 0, user_id: userId, role: 'parent', relationship: null, email: '', display_name: name ? `${name} (${label})` : label, created_at: '' });
  };
  add(expense.paid_by_user_id, expense.paid_by_name);
  for (const s of expense.shares) add(s.user_id, null);
  return extra.length ? [...members, ...extra] : members;
};
