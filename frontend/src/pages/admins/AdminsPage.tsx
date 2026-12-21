import { Toaster } from '@/pg-ui/components/ui/sonner';
import { ensurePgAdminI18n } from '@/pg-ui/i18n/admin-pages-bridge';
import PgAdminsPage from '@/pg-ui/pages/_dashboard.admins';

ensurePgAdminI18n();

export default function AdminsPage() {
  return (
    <>
      <PgAdminsPage />
      <Toaster richColors position="top-center" />
    </>
  );
}
