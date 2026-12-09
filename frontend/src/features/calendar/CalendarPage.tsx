import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import FullCalendar from '@fullcalendar/react';
import type { DatesSetArg, DateSelectArg, EventClickArg, EventDropArg, EventInput as FcEventInput } from '@fullcalendar/core';
import dayGridPlugin from '@fullcalendar/daygrid';
import timeGridPlugin from '@fullcalendar/timegrid';
import listPlugin from '@fullcalendar/list';
import interactionPlugin, { type EventResizeDoneArg } from '@fullcalendar/interaction';
import deLocale from '@fullcalendar/core/locales/de';
import enLocale from '@fullcalendar/core/locales/en-gb';
import { CalendarDays, ChevronLeft, ChevronRight, Plus, Settings2 } from 'lucide-react';
import api from '../../api';
import { useCan, useFeatures } from '../../store';
import type { FamilyMember, Person } from '../../types';
import { fetchAllPersons } from '../../persons';
import { Alert, Button, IconButton, PageHeader, Select } from '../../ui';
import { cn } from '../../lib/cn';
import { extractError } from '../../utils/apiError';
import { calendarApi } from './api';
import { CATEGORIES, HOLIDAY_KEY, categoryLabel, eventColor, readBool, writeBool } from './constants';
import { EventDialog, type Draft } from './EventDialog';
import { CalendarSettings } from './CalendarSettings';
import { PendingConfirmations } from './PendingConfirmations';
import { ScopeDialog } from './ScopeDialog';
import { shiftWeekday } from './rrule';
import { addDays, addMinutes, familyNow, fcToDate, fcToWall, minutesBetween, toWall, wallDate } from './time';
import type { EditScope, EventInput, Holiday, Occurrence, PendingConfirmation } from './types';
import './calendar.css';

type View = 'dayGridMonth' | 'timeGridWeek' | 'timeGridDay' | 'listWeek';
const VIEWS: View[] = ['dayGridMonth', 'timeGridWeek', 'timeGridDay', 'listWeek'];

const isPhone = () => typeof window !== 'undefined' && window.matchMedia('(max-width: 639px)').matches;

const inputFromOccurrence = (o: Occurrence): EventInput => ({
  title: o.title,
  description: o.description,
  location: o.location,
  start: o.all_day ? wallDate(o.start) : toWall(o.start).slice(0, 16),
  end: o.all_day ? wallDate(o.end) : toWall(o.end).slice(0, 16),
  all_day: o.all_day,
  rrule: o.rrule ?? '',
  category: o.category,
  color: o.color,
  visibility: o.visibility,
  person_ids: o.participants.filter((p) => p.person_id !== null).map((p) => p.person_id as number),
  user_ids: o.participants.filter((p) => p.user_id !== null).map((p) => p.user_id as number),
  reminders: o.reminders,
});

const FilterChip = ({ active, onClick, children, color }: { active: boolean; onClick: () => void; children: ReactNode; color?: string }) => (
  <button
    type="button"
    aria-pressed={active}
    onClick={onClick}
    className={cn(
      'inline-flex min-h-[36px] items-center gap-1.5 rounded-full border px-3 py-1 text-sm whitespace-nowrap transition-colors',
      active ? 'border-violet-500 bg-violet-50 text-violet-700 font-medium' : 'border-stone-200 bg-white text-stone-600 hover:bg-stone-50',
    )}
  >
    {color && <span className="h-2.5 w-2.5 rounded-full" style={{ background: color }} />}
    {children}
  </button>
);

/**
 * Loads an event for the dialog. With a date (YYYY-MM-DD in the family timezone) the
 * occurrence of that day is resolved, so a link to a later occurrence of a series edits
 * that one and not the first; without a match the series master is returned.
 */
const resolveOccurrence = async (eventId: number, date?: string): Promise<Occurrence> => {
  if (date) {
    const items = await calendarApi.list({ from: date, to: addDays(date, 1) });
    const occurrence = items.find((o) => o.id === eventId);
    if (occurrence) return occurrence;
  }
  return calendarApi.get(eventId);
};

interface MovePrompt {
  occurrence: Occurrence;
  input: EventInput;
  revert: () => void;
}

export const CalendarPage = () => {
  const { t, i18n } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const features = useFeatures((s) => s.features);
  const [params, setParams] = useSearchParams();
  const calRef = useRef<FullCalendar>(null);
  const [view, setView] = useState<View>(() => (isPhone() ? 'listWeek' : 'dayGridMonth'));
  const [title, setTitle] = useState('');
  const [range, setRange] = useState<{ start: string; end: string } | null>(null);
  const [occurrences, setOccurrences] = useState<Occurrence[]>([]);
  const [holidays, setHolidays] = useState<Holiday[]>([]);
  const [pending, setPending] = useState<PendingConfirmation[]>([]);
  const [persons, setPersons] = useState<Person[]>([]);
  const [members, setMembers] = useState<FamilyMember[]>([]);
  const [personFilter, setPersonFilter] = useState<number[]>([]);
  const [categoryFilter, setCategoryFilter] = useState<string[]>([]);
  const [showHolidays, setShowHolidays] = useState(() => readBool(HOLIDAY_KEY, true));
  const [draft, setDraft] = useState<{ key: number; draft: Draft } | null>(null);
  const [move, setMove] = useState<MovePrompt | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [version, setVersion] = useState(0);
  const request = useRef(0);
  const writable = can('calendar.write');
  const holidaysEnabled = !!features?.holidays;

  const reload = useCallback(() => setVersion((v) => v + 1), []);

  useEffect(() => {
    void fetchAllPersons()
      .then(setPersons)
      .catch(() => setPersons([]));
    void api
      .get<{ members: FamilyMember[] }>('/family')
      .then((r) => setMembers(r.data.members))
      .catch(() => setMembers([]));
  }, []);

  useEffect(() => {
    void calendarApi
      .pending()
      .then(setPending)
      .catch(() => setPending([]));
  }, [version]);

  useEffect(() => {
    if (!range) return;
    const id = ++request.current;
    calendarApi
      .list({ from: range.start, to: range.end, persons: personFilter, categories: categoryFilter })
      .then((items) => {
        if (id === request.current) setOccurrences(items);
      })
      .catch((err: unknown) => {
        if (id === request.current) setError(extractError(err, tc('error')));
      });
  }, [range, personFilter, categoryFilter, version, tc]);

  useEffect(() => {
    if (!range || !showHolidays || !holidaysEnabled) return;
    // A late answer for an earlier range must not replace the current holidays.
    let active = true;
    calendarApi
      .holidays(range.start, addDays(range.end, -1))
      .then((items) => {
        if (active) setHolidays(items);
      })
      .catch(() => {
        if (active) setHolidays([]);
      });
    return () => {
      active = false;
    };
  }, [range, showHolidays, holidaysEnabled, i18n.language]);

  const openEvent = useCallback(
    (eventId: number, date?: string) => {
      resolveOccurrence(eventId, date)
        .then((occurrence) => setDraft({ key: Date.now(), draft: { occurrence } }))
        .catch((err: unknown) => setError(extractError(err, tc('error'))));
    },
    [tc],
  );

  // Deep link from notifications: /calendar?date=YYYY-MM-DD&event=ID
  useEffect(() => {
    const raw = params.get('date');
    const eventId = Number(params.get('event'));
    if (!raw && !eventId) return;
    const date = raw && /^\d{4}-\d{2}-\d{2}$/.test(raw) ? raw : undefined;
    if (date) calRef.current?.getApi().gotoDate(date);
    if (eventId > 0) {
      resolveOccurrence(eventId, date)
        .then((occurrence) => setDraft({ key: Date.now(), draft: { occurrence } }))
        .catch((err: unknown) => setError(extractError(err, tc('error'))));
    }
    setParams({}, { replace: true });
  }, [params, setParams, tc]);

  const fcEvents = useMemo<FcEventInput[]>(() => {
    const list: FcEventInput[] = occurrences.map((o) => {
      const color = eventColor(o);
      return {
        id: `${o.id}|${o.occurrence_start}`,
        title: o.title,
        start: o.all_day ? wallDate(o.start) : toWall(o.start),
        end: o.all_day ? wallDate(o.end) : toWall(o.end),
        allDay: o.all_day,
        backgroundColor: color,
        borderColor: color,
        editable: o.can_edit,
        classNames: [o.visibility === 'private' ? 'fj-private' : '', o.series ? 'fj-series' : ''].filter(Boolean),
        extendedProps: { occurrence: o },
      };
    });
    if (showHolidays && holidaysEnabled) {
      const asList = view === 'listWeek';
      holidays.forEach((h, i) =>
        list.push({
          id: `holiday-${i}-${h.date_from}`,
          title: h.name,
          start: h.date_from,
          end: addDays(h.date_to, 1),
          allDay: true,
          editable: false,
          display: asList ? 'auto' : 'background',
          backgroundColor: h.type === 'public' ? '#fecaca' : '#bae6fd',
          borderColor: h.type === 'public' ? '#fca5a5' : '#7dd3fc',
          textColor: '#44403c',
          classNames: ['fj-holiday', `fj-holiday-${h.type}`],
          extendedProps: { holiday: h },
        }),
      );
    }
    return list;
  }, [occurrences, holidays, showHolidays, holidaysEnabled, view]);

  const onDatesSet = (arg: DatesSetArg) => {
    setTitle(arg.view.title);
    const next = { start: fcToDate(arg.start), end: fcToDate(arg.end) };
    setRange((r) => (r && r.start === next.start && r.end === next.end ? r : next));
  };

  const onSelect = (arg: DateSelectArg) => {
    arg.view.calendar.unselect();
    if (!writable) return;
    if (arg.allDay) {
      setDraft({ key: Date.now(), draft: { start: fcToDate(arg.start), end: fcToDate(arg.end), allDay: true } });
    } else {
      setDraft({ key: Date.now(), draft: { start: fcToWall(arg.start), end: fcToWall(arg.end), allDay: false } });
    }
  };

  const onEventClick = (arg: EventClickArg) => {
    const o = arg.event.extendedProps.occurrence as Occurrence | undefined;
    if (o) setDraft({ key: Date.now(), draft: { occurrence: o } });
  };

  const saveMove = async (prompt: MovePrompt, scope: EditScope) => {
    const o = prompt.occurrence;
    const input = { ...prompt.input };
    if (scope !== 'this' && input.rrule) input.rrule = shiftWeekday(input.rrule, wallDate(o.start), input.start.slice(0, 10));
    try {
      // A modified occurrence may carry its own title, description and location; moving
      // the series must keep the series values instead of copying the exception's.
      if (scope !== 'this' && o.modified) {
        const master = await calendarApi.get(o.id);
        input.title = master.title;
        input.description = master.description;
        input.location = master.location;
      }
      await calendarApi.update(o.id, { ...input, scope, occurrence_start: o.occurrence_start });
      reload();
    } catch (err) {
      prompt.revert();
      setError(extractError(err, tc('error')));
    }
  };

  const onMove = (arg: EventDropArg | EventResizeDoneArg) => {
    const o = arg.event.extendedProps.occurrence as Occurrence | undefined;
    if (!o || !arg.event.start) {
      arg.revert();
      return;
    }
    const allDay = arg.event.allDay;
    const input = inputFromOccurrence(o);
    input.all_day = allDay;
    if (allDay) {
      input.start = fcToDate(arg.event.start);
      input.end = arg.event.end ? fcToDate(arg.event.end) : addDays(input.start, 1);
    } else {
      input.start = fcToWall(arg.event.start);
      const duration = o.all_day ? 60 : minutesBetween(toWall(o.start), toWall(o.end));
      input.end = arg.event.end ? fcToWall(arg.event.end) : addMinutes(input.start, duration);
    }
    const prompt = { occurrence: o, input, revert: arg.revert };
    if (o.series) setMove(prompt);
    else void saveMove(prompt, 'all');
  };

  const api_ = () => calRef.current?.getApi();
  const changeView = (v: View) => {
    setView(v);
    api_()?.changeView(v);
  };
  const toggleHolidays = () => {
    writeBool(HOLIDAY_KEY, !showHolidays);
    setShowHolidays(!showHolidays);
  };
  const children = persons.filter((p) => p.is_child);
  const newEvent = () => {
    // familyNow() holds the family wall time in its UTC fields; default to the next full hour.
    const start = addMinutes(`${fcToWall(familyNow()).slice(0, 13)}:00`, 60);
    setDraft({ key: Date.now(), draft: { start, end: addMinutes(start, 60), allDay: false } });
  };

  return (
    <div>
      <PageHeader
        title={t('title')}
        icon={<CalendarDays size={20} />}
        actions={
          <>
            <IconButton label={t('settings_title')} className="p-2.5 border border-stone-200 bg-white" onClick={() => setSettingsOpen(true)}>
              <Settings2 size={18} />
            </IconButton>
            {writable && (
              <Button icon={<Plus size={16} />} onClick={newEvent}>
                {t('new_event')}
              </Button>
            )}
          </>
        }
      />
      {error && (
        <Alert tone="error" className="mb-4" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      <PendingConfirmations items={pending} onChanged={reload} onOpen={(id, start) => openEvent(id, wallDate(start))} onError={setError} />

      <div className="flex flex-wrap items-center gap-2 mb-3">
        <div className="flex items-center gap-1">
          <IconButton label={t('previous')} className="p-2.5 border border-stone-200 bg-white" onClick={() => api_()?.prev()}>
            <ChevronLeft size={18} />
          </IconButton>
          <Button variant="secondary" onClick={() => api_()?.gotoDate(familyNow())}>
            {tc('today')}
          </Button>
          <IconButton label={t('next')} className="p-2.5 border border-stone-200 bg-white" onClick={() => api_()?.next()}>
            <ChevronRight size={18} />
          </IconButton>
        </div>
        <h2 className="text-base font-semibold text-stone-800 flex-1 min-w-[8rem]">{title}</h2>
        <Select className="w-auto" value={view} aria-label={t('view')} onChange={(e) => changeView(e.target.value as View)}>
          {VIEWS.map((v) => (
            <option key={v} value={v}>
              {t(`view_${v}`)}
            </option>
          ))}
        </Select>
      </div>

      <div className="flex gap-2 overflow-x-auto pb-2 mb-2 -mx-1 px-1">
        {children.map((c) => (
          <FilterChip key={c.id} active={personFilter.includes(c.id)} onClick={() => setPersonFilter((l) => (l.includes(c.id) ? l.filter((x) => x !== c.id) : [...l, c.id]))}>
            {c.name}
          </FilterChip>
        ))}
        {children.length > 0 && <span className="w-px bg-stone-200 flex-shrink-0" />}
        {CATEGORIES.map((c) => (
          <FilterChip key={c} active={categoryFilter.includes(c)} onClick={() => setCategoryFilter((l) => (l.includes(c) ? l.filter((x) => x !== c) : [...l, c]))}>
            {categoryLabel(t, c)}
          </FilterChip>
        ))}
        {holidaysEnabled && (
          <>
            <span className="w-px bg-stone-200 flex-shrink-0" />
            <FilterChip active={showHolidays} onClick={toggleHolidays} color="#fca5a5">
              {t('holidays')}
            </FilterChip>
          </>
        )}
      </div>

      <div className="fj-calendar rounded-lg border border-stone-200 bg-white p-2 sm:p-3">
        <FullCalendar
          ref={calRef}
          plugins={[dayGridPlugin, timeGridPlugin, listPlugin, interactionPlugin]}
          initialView={view}
          initialDate={familyNow()}
          headerToolbar={false}
          timeZone="UTC"
          now={familyNow}
          locale={i18n.language === 'en' ? enLocale : deLocale}
          firstDay={1}
          height="auto"
          events={fcEvents}
          datesSet={onDatesSet}
          selectable={writable}
          selectMirror
          longPressDelay={350}
          selectLongPressDelay={350}
          select={onSelect}
          eventClick={onEventClick}
          editable={writable}
          eventDrop={onMove}
          eventResize={onMove}
          dayMaxEvents={3}
          nowIndicator
          scrollTime="07:00:00"
          slotMinTime="00:00:00"
          eventTimeFormat={{ hour: '2-digit', minute: '2-digit', hour12: false }}
          slotLabelFormat={{ hour: '2-digit', minute: '2-digit', hour12: false }}
          noEventsContent={() => (
            <div className="py-8 text-center">
              <p className="text-sm font-medium text-stone-700">{t('empty')}</p>
              <p className="text-sm text-stone-500 mt-1">{writable ? t('empty_hint') : t('empty_hint_readonly')}</p>
              {writable && (
                <Button className="mt-3" icon={<Plus size={15} />} onClick={newEvent}>
                  {t('new_event')}
                </Button>
              )}
            </div>
          )}
        />
      </div>

      {draft && (
        <EventDialog
          key={draft.key}
          draft={draft.draft}
          members={members}
          persons={persons}
          onClose={() => setDraft(null)}
          onSaved={() => {
            setDraft(null);
            reload();
          }}
        />
      )}
      <ScopeDialog
        open={move !== null}
        mode="edit"
        onCancel={() => {
          move?.revert();
          setMove(null);
        }}
        onChoose={(scope) => {
          const m = move;
          setMove(null);
          if (m) void saveMove(m, scope);
        }}
      />
      <CalendarSettings open={settingsOpen} onClose={() => setSettingsOpen(false)} persons={persons} onChanged={reload} />
    </div>
  );
};
