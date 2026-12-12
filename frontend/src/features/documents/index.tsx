import { FolderLock } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const DocumentsPage = lazyNamed(() => import('./DocumentsPage'), 'DocumentsPage');

const feature: FeatureModule = {
  routes: [
    { path: 'documents', element: <DocumentsPage /> },
    { path: 'documents/:folderId', element: <DocumentsPage /> },
  ],
  nav: [
    {
      to: '/documents',
      label: 'nav',
      ns: 'documents',
      icon: <FolderLock size={17} />,
      section: 'records',
      order: 20,
      cap: 'documents.read',
    },
  ],
};

export default feature;
