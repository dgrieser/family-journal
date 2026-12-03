import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import api from '../../api';
import { Alert, Button, Checkbox, Field, Input, Modal, Select } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { useAuthStore } from '../../store';
import { extractError } from '../../utils/apiError';
import { LIST_KINDS, LIST_VISIBILITIES, type ListKind, type ListTemplate, type ListVisibility, type TodoList } from './types';

interface Props {
  open: boolean;
  onClose: () => void;
  onSaved: (list: TodoList) => void;
  /** Existing list to edit; without it a new list is created. */
  list?: TodoList | null;
  templates?: ListTemplate[];
  initialTemplateId?: number | null;
}

/** Create or edit a list: title, kind, visibility, child, pin and (new lists) template. */
export const ListFormModal = ({ open, onClose, onSaved, list, templates = [], initialTemplateId = null }: Props) => {
  const { t } = useTranslation('lists');
  const { t: tc } = useTranslation('common');
  const user = useAuthStore((s) => s.user);
  const isParent = user?.member_role === 'owner' || user?.member_role === 'parent';
  const initialTemplate = templates.find((tp) => tp.id === initialTemplateId);
  const [title, setTitle] = useState(list?.title ?? initialTemplate?.title ?? '');
  const [kind, setKind] = useState<ListKind>(list?.kind ?? initialTemplate?.kind ?? 'todo');
  const [visibility, setVisibility] = useState<ListVisibility>(list?.visibility ?? 'family');
  const [personId, setPersonId] = useState<number | null>(list?.person_id ?? null);
  const [pinned, setPinned] = useState(list?.pinned ?? false);
  const [templateId, setTemplateId] = useState<number | null>(initialTemplateId);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const isCreator = !list || list.created_by_user_id === user?.id;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      const body = { title, kind, visibility, person_id: personId, pinned, template_id: list ? undefined : templateId };
      const res = list ? await api.put<TodoList>(`/lists/${list.id}`, body) : await api.post<TodoList>('/lists', body);
      onSaved(res.data);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  const pickTemplate = (id: number | null) => {
    setTemplateId(id);
    const tp = templates.find((x) => x.id === id);
    if (tp) {
      setKind(tp.kind);
      if (!title.trim()) setTitle(tp.title);
    }
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={list ? t('edit_list') : t('new_list')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="list-form" loading={saving}>
            {list ? tc('save') : tc('create')}
          </Button>
        </>
      }
    >
      <form id="list-form" onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        {!list && templates.length > 0 && (
          <Field label={t('from_template')}>
            <Select value={templateId ?? ''} onChange={(e) => pickTemplate(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t('no_template')}</option>
              {templates.map((tp) => (
                <option key={tp.id} value={tp.id}>
                  {tp.title} ({t('template_items', { count: tp.item_count })})
                </option>
              ))}
            </Select>
          </Field>
        )}
        <Field label={tc('title')}>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={255} autoFocus />
        </Field>
        <div className="grid sm:grid-cols-2 gap-4">
          <Field label={t('kind_label')}>
            <Select value={kind} onChange={(e) => setKind(e.target.value as ListKind)}>
              {LIST_KINDS.map((k) => (
                <option key={k} value={k}>
                  {t(`kind_${k}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('visibility_label')} hint={t(`visibility_${visibility}_hint`)}>
            <Select value={visibility} onChange={(e) => setVisibility(e.target.value as ListVisibility)}>
              {LIST_VISIBILITIES.filter((v) => (v !== 'parents' || isParent) && (v !== 'private' || isCreator)).map((v) => (
                <option key={v} value={v}>
                  {t(`visibility_${v}`)}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <Field label={tc('child')}>
          <ChildSelect value={personId} onChange={setPersonId} />
        </Field>
        <Checkbox label={t('pin_on_top')} checked={pinned} onChange={(e) => setPinned(e.target.checked)} />
      </form>
    </Modal>
  );
};
