import { CalendarDays } from 'lucide-react';
import type { FeatureModule } from '../types';
import { LazyCalendarPage } from './LazyCalendarPage';

const feature: FeatureModule = {
  routes: [{ path: 'calendar', element: <LazyCalendarPage /> }],
  nav: [
    {
      to: '/calendar',
      label: 'nav',
      ns: 'calendar',
      icon: <CalendarDays size={17} />,
      section: 'overview',
      order: 20,
      cap: 'calendar.read',
    },
  ],
};

export default feature;
