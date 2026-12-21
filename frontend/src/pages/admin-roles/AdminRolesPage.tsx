import { Toaster } from '@/pg-ui/components/ui/sonner';
import { ensurePgAdminI18n } from '@/pg-ui/i18n/admin-pages-bridge';
import PgAdminRolesPage from '@/pg-ui/pages/_dashboard.admin-roles';

ensurePgAdminI18n();

export default function AdminRolesPage() {
  return (
    <>
      <PgAdminRolesPage />
      <Toaster richColors position="top-center" />
    </>
  );
}
