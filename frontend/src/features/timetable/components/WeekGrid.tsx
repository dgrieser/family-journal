import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { cn } from '../../../lib/cn';
import { subjectColor } from '../api';
import type { Lesson } from '../types';

interface Row {
  key: string;
  period: number | null;
  starts: string;
  ends: string;
}

/** Rows of the grid: one per period (or start time when no period is set). */
const rowsOf = (lessons: Lesson[]): Row[] => {
  const map = new Map<string, Row>();
  for (const l of lessons) {
    const key = l.period !== null ? `p${l.period}` : `t${l.starts}`;
    const row = map.get(key);
    if (!row) map.set(key, { key, period: l.period, starts: l.starts, ends: l.ends });
    else if (l.starts < row.starts) row.starts = l.starts;
  }
  return [...map.values()].sort((a, b) => a.starts.localeCompare(b.starts) || (a.period ?? 0) - (b.period ?? 0));
};

const inRow = (l: Lesson, r: Row) => (r.period !== null ? l.period === r.period : l.period === null && l.starts === r.starts);

interface Props {
  lessons: Lesson[];
  /** Show the lessons of this A/B week (null = plain timetable). */
  week: 'a' | 'b' | null;
  canEdit: boolean;
  onLesson: (index: number) => void;
  onEmpty: (weekday: number, row: { period: number | null; starts: string; ends: string }) => void;
}

/** Weekly grid: weekdays as columns, periods as rows, subject colors. */
export const WeekGrid = ({ lessons, week, canEdit, onLesson, onEmpty }: Props) => {
  const { t } = useTranslation('timetable');
  const weekend = lessons.some((l) => l.weekday > 5);
  const days = weekend ? [1, 2, 3, 4, 5, 6, 7] : [1, 2, 3, 4, 5];
  const visible = lessons.map((l, i) => ({ l, i })).filter(({ l }) => !week || l.week === 'all' || l.week === week);
  const rows = rowsOf(visible.map((v) => v.l));

  return (
    <div className="overflow-x-auto -mx-1 px-1">
      <table className="w-full table-fixed border-separate border-spacing-1 text-xs" style={{ minWidth: weekend ? 460 : 330 }}>
        <thead>
          <tr>
            <th className="w-11" />
            {days.map((d) => (
              <th key={d} className="font-medium text-stone-500 py-1">
                {t(`weekday_short.${d}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.key}>
              <th className="align-top text-left font-normal text-stone-400 leading-tight pt-1">
                {r.period !== null && <span className="block font-semibold text-stone-600">{r.period}.</span>}
                <span className="block">{r.starts}</span>
              </th>
              {days.map((d) => {
                const cell = visible.filter(({ l }) => l.weekday === d && inRow(l, r));
                return (
                  <td key={d} className="align-top p-0">
                    {cell.length === 0 ? (
                      canEdit ? (
                        <button
                          type="button"
                          aria-label={t('add_lesson')}
                          className="w-full min-h-[44px] rounded-md border border-dashed border-stone-200 text-stone-300 hover:border-violet-300 hover:text-violet-500 flex items-center justify-center"
                          onClick={() => onEmpty(d, r)}
                        >
                          <Plus size={14} />
                        </button>
                      ) : (
                        <div className="min-h-[44px]" />
                      )
                    ) : (
                      <div className="space-y-1">
                        {cell.map(({ l, i }) => (
                          <button
                            key={i}
                            type="button"
                            disabled={!canEdit}
                            onClick={() => onLesson(i)}
                            className={cn('w-full min-h-[44px] rounded-md px-1.5 py-1 text-left text-white leading-tight disabled:cursor-default')}
                            style={{ backgroundColor: subjectColor(l) }}
                            title={[l.subject_long || l.subject, l.teacher, l.room, `${l.starts}–${l.ends}`].filter(Boolean).join(' · ')}
                          >
                            <span className="block font-semibold truncate">
                              {l.subject}
                              {l.week !== 'all' && <span className="ml-1 opacity-80 uppercase">{l.week}</span>}
                            </span>
                            {(l.room || l.teacher) && <span className="block truncate opacity-90">{l.room || l.teacher}</span>}
                          </button>
                        ))}
                      </div>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};
