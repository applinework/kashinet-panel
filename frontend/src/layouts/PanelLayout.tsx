import { useCallback, useEffect, useMemo, useState } from 'react';
import { Button, ConfigProvider, Dropdown, Layout, Modal, Space, Tag, Typography, message } from 'antd';
import type { MenuProps } from 'antd';
import { Outlet, useLocation } from 'react-router';
import {
  AndroidOutlined,
  BellOutlined,
  CheckCircleOutlined,
  ClockCircleOutlined,
  CloseCircleOutlined,
  DatabaseOutlined,
  DownloadOutlined,
  GlobalOutlined,
  MoonOutlined,
  SunOutlined,
} from '@ant-design/icons';

import { useWebSocketBridge } from '@/api/websocketBridge';
import { usePageTitle } from '@/hooks/usePageTitle';
import { pauseAnimationsUntilLeave, useTheme } from '@/hooks/useTheme';
import { useAdmin } from '@/pg-ui/hooks/use-admin';
import { HttpUtil, LanguageManager } from '@/utils';
import AppSidebar from '@/layouts/AppSidebar';
import AppDownloadModal from '@/components/AppDownloadModal';
import type { BeforeInstallPromptEvent } from '@/components/AppDownloadModal';
import './PanelLayout.css';

const ROUTE_TITLES: Record<string, string> = {
  '/': 'Dashboard',
  '/inbounds': 'Inbounds',
  '/clients': 'Clients',
  '/groups': 'Groups',
  '/nodes': 'Nodes',
  '/hosts': 'Hosts',
  '/admins': 'Admins',
  '/admin-roles': 'Admin Roles',
  '/ops': 'مرکز عملیات هوشمند / Smart Ops Hub',
  '/outbound': 'Outbounds',
  '/routing': 'Routing',
  '/settings': 'Panel Settings',
  '/xray': 'Xray Configs',
  '/api-docs': 'API Docs',
};

export default function PanelLayout() {
  useWebSocketBridge();
  usePageTitle();
  const { isDark, isUltra, toggleTheme, toggleUltra, antdThemeConfig } = useTheme();
  const { admin } = useAdmin();
  const { pathname } = useLocation();
  const [lang, setLang] = useState<string>(() => LanguageManager.getLanguage());
  const [wiping, setWiping] = useState(false);

  const currentLangObj = useMemo(() => {
    const list = LanguageManager.supportedLanguages as { value: string; name: string; icon: string }[];
    return list.find((l) => l.value === lang) || list[0];
  }, [lang]);

  const langItems = useMemo<MenuProps['items']>(
    () =>
      (LanguageManager.supportedLanguages as { value: string; name: string; icon: string }[]).map((l) => ({
        key: l.value,
        label: (
          <span className="orb-lang-item">
            <span>{l.icon}</span>
            <span>{l.name}</span>
          </span>
        ),
      })),
    [],
  );

  const onLangSelect = useCallback<NonNullable<MenuProps['onClick']>>(({ key }) => {
    const next = String(key);
    setLang(next);
    LanguageManager.setLanguage(next);
  }, []);

  const handleThemeToggle = useCallback(() => {
    setWiping(true);
    pauseAnimationsUntilLeave('orb-theme-btn');
    if (isUltra) toggleUltra();
    toggleTheme();
    window.setTimeout(() => setWiping(false), 520);
  }, [isUltra, toggleUltra, toggleTheme]);

  const adminName = admin?.username || 'Admin';
  const adminInitial = adminName.charAt(0).toUpperCase();
  const isOwnerAdmin = Boolean(
    admin?.role?.is_owner ||
      admin?.role?.ownerRole ||
      admin?.role?.owner_role,
  );
  const [backupStatus, setBackupStatus] = useState<'approved' | 'pending' | 'rejected' | ''>('');
  const [backupRequesting, setBackupRequesting] = useState(false);
  const [pendingBackupRequests, setPendingBackupRequests] = useState<
    { id: number; username: string; roleName?: string; totalUsers?: number; backupRequestedAt?: number }[]
  >([]);
  const [backupRequestsModalOpen, setBackupRequestsModalOpen] = useState(false);
  const [backupActionLoadingId, setBackupActionLoadingId] = useState<number | null>(null);
  const [appModalOpen, setAppModalOpen] = useState(false);
  const [deferredInstallPrompt, setDeferredInstallPrompt] = useState<BeforeInstallPromptEvent | null>(null);

  useEffect(() => {
    const onBeforeInstallPrompt = (e: Event) => {
      e.preventDefault();
      setDeferredInstallPrompt(e as BeforeInstallPromptEvent);
    };
    window.addEventListener('beforeinstallprompt', onBeforeInstallPrompt);
    return () => window.removeEventListener('beforeinstallprompt', onBeforeInstallPrompt);
  }, []);

  useEffect(() => {
    if (!admin) return;
    if (isOwnerAdmin || admin.canDownloadBackup || admin.can_download_backup) {
      setBackupStatus('approved');
      return;
    }
    const raw = String(admin.backupRequestStatus ?? admin.backup_request_status ?? '');
    if (raw === 'pending' || raw === 'approved' || raw === 'rejected') {
      setBackupStatus(raw);
    } else {
      setBackupStatus('');
    }
  }, [admin, isOwnerAdmin]);

  useEffect(() => {
    if (!admin || isOwnerAdmin || backupStatus !== 'pending') return;
    const timer = window.setInterval(async () => {
      try {
        const res = await HttpUtil.get<{
          canDownloadBackup?: boolean;
          can_download_backup?: boolean;
          backupRequestStatus?: string;
          backup_request_status?: string;
        }>('/panel/api/admins/current', undefined, { silent: true });
        if (!res?.success || !res.obj) return;
        if (res.obj.canDownloadBackup || res.obj.can_download_backup) {
          setBackupStatus('approved');
          message.success('درخواست بکاپ شما تایید شد! اکنون می‌توانید دانلود کنید.');
        } else {
          const st = res.obj.backupRequestStatus || res.obj.backup_request_status || '';
          if (st === 'rejected') setBackupStatus('rejected');
        }
      } catch {
        // ignore transient poll errors
      }
    }, 15000);
    return () => window.clearInterval(timer);
  }, [admin, isOwnerAdmin, backupStatus]);

  useEffect(() => {
    if (!isOwnerAdmin) return;
    let active = true;
    (async () => {
      try {
        const res = await HttpUtil.get<
          { id: number; username: string; roleName?: string; totalUsers?: number; backupRequestedAt?: number }[]
        >('/panel/api/admins/backupRequests', undefined, { silent: true });
        if (active && res?.success && Array.isArray(res.obj) && res.obj.length > 0) {
          setPendingBackupRequests(res.obj);
          setBackupRequestsModalOpen(true);
        }
      } catch {
        // ignore
      }
    })();
    return () => {
      active = false;
    };
  }, [isOwnerAdmin]);

  const handleResellerBackupClick = useCallback(async () => {
    if (isOwnerAdmin || backupStatus === 'approved') {
      window.location.href = `${window.X_UI_BASE_PATH || ''}panel/api/admins/backup`;
      return;
    }
    if (backupStatus === 'pending') {
      message.info('درخواست بکاپ شما در انتظار تایید ادمین است.');
      return;
    }
    setBackupRequesting(true);
    try {
      const res = await HttpUtil.post<{ status?: string }>(
        '/panel/api/admins/backupRequest',
        {},
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      );
      if (res?.success) {
        const nextStatus = res.obj?.status === 'approved' ? 'approved' : 'pending';
        setBackupStatus(nextStatus);
        if (nextStatus === 'approved') {
          window.location.href = `${window.X_UI_BASE_PATH || ''}panel/api/admins/backup`;
        } else {
          message.success('درخواست بکاپ برای ادمین ارسال شد و در انتظار تایید است.');
        }
      } else {
        message.error(res?.msg || 'Failed to send backup request');
      }
    } finally {
      setBackupRequesting(false);
    }
  }, [isOwnerAdmin, backupStatus]);

  const handleBackupDecision = useCallback(
    async (reqAdmin: { id: number; username: string }, enabled: boolean) => {
      setBackupActionLoadingId(reqAdmin.id);
      try {
        const res = await HttpUtil.post(
          `/panel/api/admins/backupPermission/${reqAdmin.id}`,
          { enabled },
          { headers: { 'Content-Type': 'application/json' }, silent: true },
        );
        if (res?.success) {
          setPendingBackupRequests((prev) => {
            const next = prev.filter((item) => item.id !== reqAdmin.id);
            if (next.length === 0) setBackupRequestsModalOpen(false);
            return next;
          });
          if (enabled) {
            message.success(`دانلود بکاپ برای «${reqAdmin.username}» تایید شد.`);
          } else {
            message.info(`درخواست بکاپ «${reqAdmin.username}» رد شد.`);
          }
        } else {
          message.error(res?.msg || 'Failed to update backup permission');
        }
      } finally {
        setBackupActionLoadingId(null);
      }
    },
    [],
  );

  const pageTitle = ROUTE_TITLES[pathname] || 'KashiNet';

  return (
    <ConfigProvider theme={antdThemeConfig}>
      <Layout
        hasSider
        className={`orb-shell${isDark ? ' is-dark' : ' is-light'}${wiping ? ' is-wiping' : ''}`}
      >
        <AppSidebar />
        <Layout className="orb-main-col">
          <header className="orb-topbar">
            <div className="orb-topbar-left">
              <span className="orb-page-pill">{pageTitle}</span>
              <Dropdown
                menu={{ items: langItems, selectable: true, selectedKeys: [lang], onClick: onLangSelect }}
                trigger={['click']}
                placement="bottomLeft"
              >
                <button type="button" className="orb-pill-btn">
                  <GlobalOutlined className="orb-pill-icon" />
                  <span>{currentLangObj?.value?.split('-')[0]?.toUpperCase() || 'EN'}</span>
                </button>
              </Dropdown>
            </div>

            <div className="orb-topbar-right">
              <button
                type="button"
                className="orb-pill-btn"
                title="Download Mobile App (APK / PWA)"
                onClick={() => setAppModalOpen(true)}
              >
                <AndroidOutlined className="orb-pill-icon" style={{ color: '#22c55e' }} />
                <span>App</span>
              </button>
              {admin && (
                <button
                  type="button"
                  className="orb-pill-btn"
                  disabled={backupRequesting}
                  title={
                    isOwnerAdmin || backupStatus === 'approved'
                      ? 'Download My DB Backup'
                      : backupStatus === 'pending'
                        ? 'Backup request pending admin approval'
                        : 'Request DB Backup'
                  }
                  onClick={handleResellerBackupClick}
                  style={
                    !isOwnerAdmin && backupStatus === 'approved'
                      ? { borderColor: '#22c55e', color: '#22c55e' }
                      : !isOwnerAdmin && backupStatus === 'pending'
                        ? { borderColor: '#f59e0b', color: '#f59e0b' }
                        : undefined
                  }
                >
                  {isOwnerAdmin ? (
                    <DatabaseOutlined className="orb-pill-icon" />
                  ) : backupStatus === 'approved' ? (
                    <CheckCircleOutlined className="orb-pill-icon" />
                  ) : backupStatus === 'pending' ? (
                    <ClockCircleOutlined className="orb-pill-icon" />
                  ) : (
                    <DownloadOutlined className="orb-pill-icon" />
                  )}
                  <span>
                    {isOwnerAdmin
                      ? 'Backup'
                      : backupStatus === 'approved'
                        ? 'DB Backup'
                        : backupStatus === 'pending'
                          ? 'Pending...'
                          : 'Request Backup'}
                  </span>
                </button>
              )}
              {isOwnerAdmin && pendingBackupRequests.length > 0 && (
                <button
                  type="button"
                  className="orb-pill-btn"
                  title="Pending reseller backup requests"
                  style={{ borderColor: '#f59e0b', color: '#f59e0b' }}
                  onClick={() => setBackupRequestsModalOpen(true)}
                >
                  <BellOutlined className="orb-pill-icon" />
                  <span>{pendingBackupRequests.length}</span>
                </button>
              )}
              <button
                id="orb-theme-btn"
                type="button"
                className="orb-icon-btn"
                aria-label="Toggle theme"
                title={isDark ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
                onClick={handleThemeToggle}
              >
                {isDark ? <MoonOutlined /> : <SunOutlined />}
              </button>

              <div className="orb-bell-wrap" title="System Active">
                <BellOutlined />
                <span className="orb-bell-badge" />
              </div>

              <div className="orb-user-chip">
                <span className="orb-user-name">{adminName}</span>
                <span className="orb-user-avatar">{adminInitial}</span>
              </div>
            </div>
          </header>

          <div className="orb-outlet-wrap">
            <Outlet />
          </div>
        </Layout>
        {wiping && <div className="orb-theme-wipe" aria-hidden="true" />}
        <Modal
          open={backupRequestsModalOpen}
          title="درخواست‌های بکاپ نمایندگان"
          onCancel={() => setBackupRequestsModalOpen(false)}
          footer={null}
          width={520}
          destroyOnHidden
        >
          <Typography.Paragraph type="secondary" style={{ marginTop: 0, marginBottom: 14 }}>
            نمایندگان زیر درخواست دانلود بکاپ دیتابیس اختصاصی کاربران خود را ثبت کرده‌اند. با تایید شما، تیک مجوز برای آن‌ها فعال شده و می‌توانند فایل را دانلود کنند.
          </Typography.Paragraph>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            {pendingBackupRequests.map((req) => (
              <div
                key={req.id}
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 12,
                  padding: '14px 16px',
                  borderRadius: 12,
                  background: 'rgba(128,128,128,0.06)',
                  border: '1px solid rgba(128,128,128,0.22)',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                  <Space size={6} wrap>
                    <Typography.Text strong style={{ fontSize: 15 }}>
                      {req.username}
                    </Typography.Text>
                    <Tag color="gold" style={{ margin: 0 }}>#{req.id}</Tag>
                    {req.roleName ? (
                      <Tag color="purple" style={{ margin: 0 }}>{req.roleName}</Tag>
                    ) : null}
                  </Space>
                  <Tag color="orange" style={{ margin: 0 }}>Pending</Tag>
                </div>

                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                    gap: '8px 12px',
                    padding: '10px 12px',
                    borderRadius: 8,
                    background: 'rgba(128,128,128,0.06)',
                    border: '1px solid rgba(128,128,128,0.14)',
                    fontSize: 12,
                  }}
                >
                  <div>
                    <Typography.Text type="secondary">نام کاربری:</Typography.Text>{' '}
                    <Typography.Text strong>{req.username}</Typography.Text>
                  </div>
                  <div>
                    <Typography.Text type="secondary">تعداد کاربران:</Typography.Text>{' '}
                    <Typography.Text strong>{req.totalUsers ?? 0}</Typography.Text>
                  </div>
                  <div style={{ gridColumn: '1 / -1' }}>
                    <Typography.Text type="secondary">زمان درخواست:</Typography.Text>{' '}
                    <Typography.Text strong dir="ltr">
                      {req.backupRequestedAt ? new Date(req.backupRequestedAt).toLocaleString() : '—'}
                    </Typography.Text>
                  </div>
                </div>

                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                  <Button
                    danger
                    size="small"
                    icon={<CloseCircleOutlined />}
                    loading={backupActionLoadingId === req.id}
                    onClick={() => handleBackupDecision(req, false)}
                  >
                    Reject
                  </Button>
                  <Button
                    type="primary"
                    size="small"
                    icon={<CheckCircleOutlined />}
                    loading={backupActionLoadingId === req.id}
                    onClick={() => handleBackupDecision(req, true)}
                  >
                    Approve
                  </Button>
                </div>
              </div>
            ))}
          </div>
        </Modal>
        <AppDownloadModal
          open={appModalOpen}
          onClose={() => setAppModalOpen(false)}
          deferredInstallPrompt={deferredInstallPrompt}
          onInstalled={() => setDeferredInstallPrompt(null)}
        />
      </Layout>
    </ConfigProvider>
  );
}
