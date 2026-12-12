import { useTranslation } from 'react-i18next';
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { Button, Card, IconButton, SectionTitle } from '../../../ui';
import type { ChildRecord, RecordType } from '../types';
import { recordSummary } from '../api';

interface Props {
  title: string;
  type: RecordType;
  records: ChildRecord[];
  canWrite: boolean;
  emptyText: string;
  onAdd: (type: RecordType) => void;
  onEdit: (r: ChildRecord) => void;
  onDelete: (r: ChildRecord) => void;
}

/** A card with the records of one type and add / edit / delete actions. */
export const RecordList = ({ title, type, records, canWrite, emptyText, onAdd, onEdit, onDelete }: Props) => {
  const { t, i18n } = useTranslation('children');
  const { t: tc } = useTranslation('common');
  return (
    <Card>
      <SectionTitle
        actions={
          canWrite && (
            <Button size="sm" variant="secondary" icon={<Plus size={14} />} onClick={() => onAdd(type)}>
              {tc('add')}
            </Button>
          )
        }
      >
        {title}
      </SectionTitle>
      {records.length === 0 ? (
        <p className="text-sm text-stone-500">{emptyText}</p>
      ) : (
        <ul className="divide-y divide-stone-100">
          {records.map((r) => {
            const { title: line, detail } = recordSummary(r, t, i18n.language);
            return (
              <li key={r.id} className="flex items-start gap-2 py-2.5">
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-medium text-stone-800 break-words">{line}</p>
                  {detail && <p className="text-xs text-stone-500 break-words">{detail}</p>}
                </div>
                {canWrite && (
                  <div className="flex shrink-0">
                    <IconButton label={tc('edit')} className="p-2.5" onClick={() => onEdit(r)}>
                      <Pencil size={16} />
                    </IconButton>
                    <IconButton label={tc('delete')} className="p-2.5" onClick={() => onDelete(r)}>
                      <Trash2 size={16} />
                    </IconButton>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
};
