import { FolderLock } from 'lucide-react';
import type { FeatureModule } from '../types';
import { DocumentsPage } from './DocumentsPage';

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
