import { useState, useEffect, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import api from '../api';
import { Users, Plus, Trash2, Edit2, Check, Baby } from 'lucide-react';
import type { PaginatedResponse, PaginationMeta, Person } from '../types';
import { extractError } from '../utils/apiError';
import { getTagColors } from '../utils/tagColors';
import { ErrorAlert } from '../components/ErrorAlert';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useAuthStore } from '../store';
import { reloadChildren } from '../hooks/useChildren';

const PAGE_SIZE = 20;

export const Persons = () => {
  const { t, i18n } = useTranslation();
  const { user } = useAuthStore();
  const [persons, setPersons] = useState<Person[]>([]);
  const [pagination, setPagination] = useState<PaginationMeta>({ page: 1, pageSize: PAGE_SIZE, totalItems: 0, totalPages: 0 });
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [isChild, setIsChild] = useState(false);
  const canWrite = !!user?.capabilities.includes('journal.write');
  const canEditOthers = user?.member_role === 'owner' || user?.member_role === 'parent';
  const [editingId, setEditingId] = useState<number | null>(null);
  const [page, setPage] = useState(1);
  const [error, setError] = useState<string | null>(null);
  const [confirmId, setConfirmId] = useState<number | null>(null);

  const [reloadKey, setReloadKey] = useState(0);
  const reloadPersons = () => setReloadKey(k => k + 1);

  useEffect(() => {
    let ignore = false;
    api.get<PaginatedResponse<Person>>('/persons', {
      params: { page, pageSize: PAGE_SIZE }
    })
      .then(res => {
        if (ignore) return;
        setPersons(res.data.items);
        setPagination(res.data.pagination);
      })
      .catch(err => console.error(err));
    return () => {
      ignore = true;
    };
  }, [page, reloadKey]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    try {
      if (editingId) {
        await api.put(`/persons/${editingId}`, { name, description, is_child: isChild });
      } else {
        await api.post('/persons', { name, description, is_child: isChild });
      }
      setName('');
      setDescription('');
      setIsChild(false);
      setEditingId(null);
      setError(null);
      setPage(1);
      reloadPersons();
      void reloadChildren();
    } catch (err) {
      setError(extractError(err, t('action_error')));
    }
  };

  const handleEdit = (p: Person) => {
    setEditingId(p.id);
    setName(p.name);
    setDescription(p.description || '');
    setIsChild(p.is_child);
    setError(null);
  };

  const handleDelete = (id: number) => {
    setConfirmId(id);
  };

  const handleConfirmDelete = async () => {
    if (confirmId === null) return;
    setConfirmId(null);
    try {
      await api.delete(`/persons/${confirmId}`);
      setError(null);
      reloadPersons();
      void reloadChildren();
    } catch (err) {
      setError(extractError(err, t('delete_error')));
    }
  };

  const inputClass = 'block w-full border border-stone-200 rounded-md px-3 py-2 text-sm text-stone-800 focus:outline-none focus:border-violet-500 focus:ring-1 focus:ring-violet-500 transition placeholder:text-stone-400';

  return (
    <div>
      <ConfirmDialog
        open={confirmId !== null}
        onConfirm={handleConfirmDelete}
        onCancel={() => setConfirmId(null)}
      />

      <h2 className="text-xl font-semibold text-stone-900 mb-6 flex items-center gap-2">
        <Users size={20} className="text-stone-400" /> {t('persons')}
      </h2>

      {error && <ErrorAlert message={error} onDismiss={() => setError(null)} className="mb-4" />}

      {/* Form card */}
      <div className="bg-white rounded-lg border border-stone-200 p-5 mb-6">
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div>
              <label className="block text-sm font-medium text-stone-700 mb-1.5">{t('name')}</label>
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className={inputClass}
                required
              />
            </div>
            <div>
              <label className="block text-sm font-medium text-stone-700 mb-1.5">{t('description')}</label>
              <input
                type="text"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                className={inputClass}
              />
            </div>
          </div>
          <label className="flex items-center gap-2 text-sm text-stone-700">
            <input type="checkbox" className="h-4 w-4 accent-violet-600" checked={isChild} onChange={(e) => setIsChild(e.target.checked)} />
            {t('is_child')}
            <span className="text-xs text-stone-400">{t('is_child_hint')}</span>
          </label>
          <div className="flex justify-end gap-2">
            {editingId && (
              <button
                type="button"
                onClick={() => { setEditingId(null); setName(''); setDescription(''); setIsChild(false); }}
                className="px-4 py-2 text-sm rounded-md border border-stone-200 text-stone-600 hover:bg-stone-50 transition-colors"
              >
                {t('cancel')}
              </button>
            )}
            <button
              type="submit"
              className="inline-flex items-center gap-2 rounded-md bg-violet-600 px-4 py-2 text-sm font-medium text-white hover:bg-violet-500 transition-colors"
            >
              {editingId ? <Check size={15} /> : <Plus size={15} />}
              {t('save')}
            </button>
          </div>
        </form>
      </div>

      {/* Table */}
      <div className="bg-white rounded-lg border border-stone-200 overflow-hidden">
        <table className="min-w-full">
          <thead>
            <tr className="border-b border-stone-100 bg-stone-50">
              <th className="px-5 py-3 text-left text-xs font-medium text-stone-400 uppercase tracking-wider">{t('name')}</th>
              <th className="px-5 py-3 text-left text-xs font-medium text-stone-400 uppercase tracking-wider">{t('description')}</th>
              <th className="hidden sm:table-cell px-5 py-3 text-left text-xs font-medium text-stone-400 uppercase tracking-wider">{t('created_by')}</th>
              <th className="hidden sm:table-cell px-5 py-3 text-left text-xs font-medium text-stone-400 uppercase tracking-wider">{t('created_at')}</th>
              <th className="px-5 py-3 text-right text-xs font-medium text-stone-400 uppercase tracking-wider"></th>
            </tr>
          </thead>
          <tbody className="divide-y divide-stone-100">
            {persons.map((p: Person) => {
              const colors = getTagColors(p.name);
              return (
              <tr key={p.id} className="hover:bg-stone-50 transition-colors">
                <td className="px-5 py-3.5">
                  <span
                    className="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-sm font-medium"
                    style={{ color: colors.color, background: colors.background, border: `1px solid ${colors.border}` }}
                  >
                    <Users size={11} />
                    {p.name}
                  </span>
                  {p.is_child && <span className="ml-2 inline-flex items-center gap-1 text-xs text-sky-700 bg-sky-50 border border-sky-200 rounded-full px-2 py-0.5"><Baby size={11} />{t('is_child')}</span>}
                  {p.creator?.email && <div className="sm:hidden text-xs text-stone-400 mt-1">{p.creator.email}</div>}
                  <div className="sm:hidden text-xs text-stone-400 mt-0.5">{new Date(p.created_at).toLocaleDateString(i18n.language, { year: 'numeric', month: 'short', day: 'numeric' })}</div>
                </td>
                <td className="px-5 py-3.5 text-sm text-stone-500">{p.description}</td>
                <td className="hidden sm:table-cell px-5 py-3.5 text-sm text-stone-500">{p.creator?.email}</td>
                <td className="hidden sm:table-cell px-5 py-3.5 text-sm text-stone-500">{new Date(p.created_at).toLocaleDateString(i18n.language, { year: 'numeric', month: 'short', day: 'numeric' })}</td>
                <td className="px-5 py-3.5 text-right">
                  {canWrite && (canEditOthers || user?.id === p.created_by_user_id) && (
                    <div className="flex justify-end gap-1">
                      <button
                        onClick={() => handleEdit(p)}
                        className="p-1.5 text-stone-400 hover:text-violet-700 hover:bg-violet-50 rounded transition-colors"
                      >
                        <Edit2 size={15} />
                      </button>
                      <button
                        onClick={() => handleDelete(p.id)}
                        className="p-1.5 text-stone-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
                      >
                        <Trash2 size={15} />
                      </button>
                    </div>
                  )}
                </td>
              </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {pagination.totalPages > 1 && (
        <div className="mt-4 flex items-center justify-between rounded-lg border border-stone-200 bg-white px-4 py-3 text-sm text-stone-500">
          <span>{t('page_status', { page: pagination.page, total: pagination.totalPages })}</span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setPage((current) => Math.max(1, current - 1))}
              disabled={pagination.page <= 1}
              className="rounded border border-stone-200 px-3 py-1 text-stone-600 hover:bg-stone-50 disabled:cursor-not-allowed disabled:opacity-40 transition-colors"
            >
              {t('previous')}
            </button>
            <button
              type="button"
              onClick={() => setPage((current) => Math.min(pagination.totalPages, current + 1))}
              disabled={pagination.page >= pagination.totalPages}
              className="rounded border border-stone-200 px-3 py-1 text-stone-600 hover:bg-stone-50 disabled:cursor-not-allowed disabled:opacity-40 transition-colors"
            >
              {t('next')}
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
