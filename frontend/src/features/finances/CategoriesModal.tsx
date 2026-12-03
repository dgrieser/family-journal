import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Pencil, Plus, Trash2 } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Field, IconButton, Input, Modal } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { userName, type FamilyMember } from '../../types';
import { extractError } from '../../utils/apiError';
import { percentFromShares, sharesFromPercent } from './split';
import type { Category } from './types';
import { categoryLabel } from './utils';

interface Editing {
  id: number | null;
  name: string;
  useDefault: boolean;
  percent: Record<number, string>;
}

/** Manage categories and their optional default split (e.g. 70/30 for therapy). */
export const CategoriesModal = ({ categories, members, onClose, onChanged }: { categories: Category[]; members: FamilyMember[]; onClose: () => void; onChanged: () => void }) => {
  const { t } = useTranslation('finances');
  const { t: tc } = useTranslation('common');
  const [editing, setEditing] = useState<Editing | null>(null);
  const [remove, setRemove] = useState<Category | null>(null);
  const [error, setError] = useState<string | null>(null);

  const edit = (c: Category | null) =>
    setEditing(
      c
        ? { id: c.id, name: categoryLabel(t, c.key, c.name), useDefault: c.default_shares.length > 0, percent: percentFromShares(c.default_shares) }
        : { id: null, name: '', useDefault: false, percent: {} },
    );

  const save = async () => {
    if (!editing) return;
    const shares = editing.useDefault ? sharesFromPercent(editing.percent, members) : [];
    if (shares === null) {
      setError(t('invalid_split'));
      return;
    }
    const original = categories.find((c) => c.id === editing.id);
    // Keep the stored German name of a default category when its label was not changed.
    const name = original && original.key && editing.name === categoryLabel(t, original.key, original.name) ? original.name : editing.name;
    try {
      const body = { name, color: original?.color ?? null, default_shares: shares.filter((s) => s.basis_points > 0) };
      if (editing.id) await api.put(`/expense-categories/${editing.id}`, body);
      else await api.post('/expense-categories', body);
      setEditing(null);
      setError(null);
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const doRemove = async () => {
    if (!remove) return;
    try {
      await api.delete(`/expense-categories/${remove.id}`);
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
    setRemove(null);
  };

  return (
    <Modal open onClose={onClose} title={t('categories')} size="lg">
      <div className="space-y-4">
        {error && (
          <Alert tone="error" onDismiss={() => setError(null)}>
            {error}
          </Alert>
        )}
        {editing ? (
          <div className="space-y-3 rounded-md border border-stone-200 p-3">
            <Field label={t('category_name')}>
              <Input value={editing.name} onChange={(e) => setEditing({ ...editing, name: e.target.value })} maxLength={120} autoFocus />
            </Field>
            <label className="flex items-center gap-2 text-sm text-stone-700">
              <input type="checkbox" className="h-4 w-4" checked={editing.useDefault} onChange={(e) => setEditing({ ...editing, useDefault: e.target.checked })} />
              {t('default_split')}
            </label>
            {editing.useDefault &&
              members.map((m) => (
                <label key={m.user_id} className="flex items-center gap-3">
                  <span className="flex-1 truncate text-sm">{userName(m)}</span>
                  <Input
                    inputMode="decimal"
                    className="w-24 text-right"
                    value={editing.percent[m.user_id] ?? ''}
                    onChange={(e) => setEditing({ ...editing, percent: { ...editing.percent, [m.user_id]: e.target.value } })}
                  />
                  <span className="text-sm text-stone-500">%</span>
                </label>
              ))}
            <div className="flex gap-2 justify-end">
              <Button variant="secondary" onClick={() => setEditing(null)}>
                {tc('cancel')}
              </Button>
              <Button onClick={save} disabled={!editing.name.trim()}>
                {tc('save')}
              </Button>
            </div>
          </div>
        ) : (
          <Button variant="secondary" icon={<Plus size={15} />} onClick={() => edit(null)}>
            {t('new_category')}
          </Button>
        )}
        <ul className="divide-y divide-stone-100">
          {categories.map((c) => (
            <li key={c.id} className="flex items-center gap-2 py-2">
              <span className="w-3 h-3 rounded-full flex-shrink-0" style={{ background: c.color ?? '#a8a29e' }} aria-hidden />
              <span className="flex-1 min-w-0 truncate text-sm">{categoryLabel(t, c.key, c.name)}</span>
              {c.default_shares.length > 0 && (
                <Badge tone="violet">
                  {c.default_shares
                    .map((s) => {
                      const m = members.find((x) => x.user_id === s.user_id);
                      return `${m ? userName(m) : '?'} ${s.basis_points / 100} %`;
                    })
                    .join(' / ')}
                </Badge>
              )}
              <IconButton label={tc('edit')} className="p-2" onClick={() => edit(c)}>
                <Pencil size={15} />
              </IconButton>
              <IconButton label={tc('delete')} className="p-2" onClick={() => setRemove(c)}>
                <Trash2 size={15} />
              </IconButton>
            </li>
          ))}
        </ul>
      </div>
      <ConfirmDialog open={!!remove} title={t('delete_category')} body={t('delete_category_body')} onCancel={() => setRemove(null)} onConfirm={doRemove} />
    </Modal>
  );
};
