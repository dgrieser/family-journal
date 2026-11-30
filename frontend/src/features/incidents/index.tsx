import { ShieldAlert } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const IncidentsPage = lazyNamed(() => import('./IncidentsPage'), 'IncidentsPage');
const IncidentEditorPage = lazyNamed(() => import('./IncidentEditorPage'), 'IncidentEditorPage');

const feature: FeatureModule = {
  routes: [
    { path: 'incidents', element: <IncidentsPage /> },
    { path: 'incidents/:id', element: <IncidentEditorPage /> },
  ],
  nav: [
    {
      to: '/incidents',
      label: 'nav',
      ns: 'incidents',
      icon: <ShieldAlert size={17} />,
      section: 'records',
      order: 40,
      cap: 'incidents',
    },
  ],
};

export default feature;
