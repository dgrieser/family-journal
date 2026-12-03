import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Trash2 } from 'lucide-react';
import api from '../../api';
import { Alert, Button, Field, Input, Modal, Select, Textarea } from '../../ui';
import { userName, type FamilyMember } from '../../types';
import { extractError } from '../../utils/apiError';
import { toLocalInput } from './dateInput';
import type { ListItem, TodoList } from './types';

interface Props {
  list: TodoList;
  item: ListItem;
  members: FamilyMember[];
  onClose: () => void;
  onSaved: () => void;
  onDelete: (item: ListItem) => void;
}

/** Members who can see the list and may therefore be assigned. */
const assignable = (list: TodoList, members: FamilyMember[]) =>
  members.filter((m) => {
    if (list.visibility === 'parents') return m.role === 'owner' || m.role === 'parent';
    if (list.visibility === 'private') return m.user_id === list.created_by_user_id;
    return true;
  });

/** Edit text, quantity, assignee, due date and reminder of an item. */
export const ItemEditModal = ({ list, item, members, onClose, onSaved, onDelete }: Props) => {
  const { t } = useTranslation('lists');
  const { t: tc } = useTranslation('common');
  const [text, setText] = useState(item.text);
  const [quantity, setQuantity] = useState(item.quantity ?? '');
  const [assignee, setAssignee] = useState<number | null>(item.assignee_user_id);
  const [due, setDue] = useState(toLocalInput(item.due_at));
  const [remind, setRemind] = useState(toLocalInput(item.remind_at));
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      await api.put(`/lists/${list.id}/items/${item.id}`, { text, quantity, assignee_user_id: assignee, due_at: due, remind_at: remind });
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
      title={t('edit_item')}
      footer={
        <>
          <Button variant="ghost" icon={<Trash2 size={14} />} className="mr-auto text-red-600" onClick={() => onDelete(item)}>
            {tc('delete')}
          </Button>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="item-form" loading={saving}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="item-form" onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={t('item_text')}>
          <Textarea value={text} onChange={(e) => setText(e.target.value)} required maxLength={1000} className="min-h-[60px]" />
        </Field>
        <div className="grid sm:grid-cols-2 gap-4">
          <Field label={t('quantity')}>
            <Input value={quantity} onChange={(e) => setQuantity(e.target.value)} maxLength={40} placeholder={t('quantity_placeholder')} />
          </Field>
          <Field label={t('assignee')}>
            <Select value={assignee ?? ''} onChange={(e) => setAssignee(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t('nobody')}</option>
              {assignable(list, members).map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {userName(m)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('due')}>
            <Input type="datetime-local" value={due} onChange={(e) => setDue(e.target.value)} />
          </Field>
          <Field label={t('remind')} hint={t('remind_hint')}>
            <Input type="datetime-local" value={remind} onChange={(e) => setRemind(e.target.value)} />
          </Field>
        </div>
      </form>
    </Modal>
  );
};
