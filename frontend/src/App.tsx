import { useEffect } from 'react';
import { BrowserRouter, Routes, Route, Navigate, useRoutes } from 'react-router-dom';
import { Login } from './pages/Login';
import { Register } from './pages/Register';
import { Timeline } from './pages/Timeline';
import { Persons } from './pages/Persons';
import { Hashtags } from './pages/Hashtags';
import { Admin } from './pages/Admin';
import { Profile } from './pages/Profile';
import { FamilyPage } from './pages/Family';
import { Notifications } from './pages/Notifications';
import { InviteAccept } from './pages/InviteAccept';
import { SharePublic } from './pages/SharePublic';
import { Layout } from './components/Layout';
import { ProtectedRoute } from './components/ProtectedRoute';
import { AdminRoute } from './components/AdminRoute';
import { useAuthStore } from './store';
import './i18n';
import { APP_ROUTES, APP_ROUTE_SEGMENTS } from './constants/routes';
import { featureRoutes } from './features/registry';

const FeatureRoutes = () => useRoutes(featureRoutes);

function App() {
  const refresh = useAuthStore((s) => s.refresh);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return (
    <BrowserRouter>
      <Routes>
        <Route path={APP_ROUTES.AUTH_LOGIN} element={<Login />} />
        <Route path={APP_ROUTES.AUTH_REGISTER} element={<Register />} />
        <Route path={APP_ROUTES.INVITE} element={<InviteAccept />} />
        <Route path={APP_ROUTES.SHARE} element={<SharePublic />} />

        <Route
          path={APP_ROUTES.ROOT}
          element={
            <ProtectedRoute>
              <Layout />
            </ProtectedRoute>
          }
        >
          <Route path={APP_ROUTE_SEGMENTS.JOURNAL} element={<Timeline />} />
          <Route path={APP_ROUTE_SEGMENTS.PERSONS} element={<Persons />} />
          <Route path={APP_ROUTE_SEGMENTS.HASHTAGS} element={<Hashtags />} />
          <Route path={APP_ROUTE_SEGMENTS.PROFILE} element={<Profile />} />
          <Route path={APP_ROUTE_SEGMENTS.FAMILY} element={<FamilyPage />} />
          <Route path={APP_ROUTE_SEGMENTS.NOTIFICATIONS} element={<Notifications />} />
          <Route
            path={APP_ROUTE_SEGMENTS.ADMIN}
            element={
              <AdminRoute>
                <Admin />
              </AdminRoute>
            }
          />
          <Route path="*" element={<FeatureRoutes />} />
        </Route>
        <Route path="*" element={<Navigate to={APP_ROUTES.ROOT} replace />} />
      </Routes>
    </BrowserRouter>
  );
}

export default App;
