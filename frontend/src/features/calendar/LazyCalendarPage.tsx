import { lazy, Suspense } from 'react';
import { Spinner } from '../../ui';

// FullCalendar is large; load the page only when the calendar is opened.
const CalendarPage = lazy(() => import('./CalendarPage').then((m) => ({ default: m.CalendarPage })));

export const LazyCalendarPage = () => (
  <Suspense fallback={<Spinner />}>
    <CalendarPage />
  </Suspense>
);
