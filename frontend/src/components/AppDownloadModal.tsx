import { Button, Modal, QRCode, Tag, Typography, message } from 'antd';
import {
  AndroidOutlined,
  DownloadOutlined,
  LinkOutlined,
  MobileOutlined,
} from '@ant-design/icons';

import CrimsonEyeBackground from '@/pages/login/CrimsonEyeBackground';
import './AppDownloadModal.css';

export interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

interface AppDownloadModalProps {
  open: boolean;
  onClose: () => void;
  deferredInstallPrompt: BeforeInstallPromptEvent | null;
  onInstalled: () => void;
}

function getPanelBaseUrl(): string {
  const base = window.X_UI_BASE_PATH || '/';
  const normalizedBase = base.startsWith('/') ? base : `/${base}`;
  return `${window.location.origin}${normalizedBase}`.replace(/\/+$/, '/');
}

export default function AppDownloadModal({
  open,
  onClose,
  deferredInstallPrompt,
  onInstalled,
}: AppDownloadModalProps) {
  const panelUrl = getPanelBaseUrl();
  const deepLink = `kashinet://connect?url=${encodeURIComponent(panelUrl)}`;
  const apkDownloadUrl = `${window.X_UI_BASE_PATH || ''}panel/api/server/getApk`;

  const handleDownloadApk = async () => {
    try {
      await navigator.clipboard?.writeText(deepLink);
    } catch {
      // Clipboard may be unavailable on non-HTTPS origins.
    }
    window.location.href = apkDownloadUrl;
    message.success('در حال دانلود اپلیکیشن... لینک اتصال خودکار پنل کپی شد.');
  };

  const handleOpenDeepLink = () => {
    window.location.href = deepLink;
  };

  const handleInstallPwa = async () => {
    if (!deferredInstallPrompt) return;
    await deferredInstallPrompt.prompt();
    const choice = await deferredInstallPrompt.userChoice;
    if (choice.outcome === 'accepted') {
      message.success('اپلیکیشن KashiNet با موفقیت نصب شد.');
      onInstalled();
    }
  };

  return (
    <Modal
      open={open}
      onCancel={onClose}
      footer={null}
      width={560}
      destroyOnHidden
      title={null}
    >
      <div className="kn-app-hero">
        <CrimsonEyeBackground />
        <div className="kn-app-hero-overlay">
          <div className="kn-app-brand">KashiNet</div>
          <div className="kn-app-sub">Mobile Management App • APK &amp; PWA</div>
        </div>
      </div>

      <div className="kn-app-grid">
        <div className="kn-app-card">
          <div className="kn-app-card-head">
            <Typography.Text strong>
              <AndroidOutlined style={{ color: '#22c55e', marginInlineEnd: 6 }} />
              Android App (.apk)
            </Typography.Text>
            <Tag color="green" style={{ margin: 0 }}>Auto-Connect</Tag>
          </div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            اپلیکیشن اختصاصی اندروید با تم Crimson Eye، نوار دسترسی سریع و اتصال خودکار به همین پنل.
          </Typography.Text>

          <div className="kn-app-qr-row">
            <QRCode value={deepLink} size={96} bgColor="#ffffff" />
            <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              <Typography.Text strong style={{ fontSize: 12 }}>
                اتصال سریع با QR
              </Typography.Text>
              <Typography.Text type="secondary" style={{ fontSize: 11 }}>
                بعد از نصب APK، این کد را اسکن کنید یا دکمه اتصال خودکار را بزنید.
              </Typography.Text>
            </div>
          </div>

          <Button
            type="primary"
            icon={<DownloadOutlined />}
            onClick={handleDownloadApk}
            block
          >
            Download KashiNet-Panel.apk
          </Button>
          <Button
            icon={<LinkOutlined />}
            onClick={handleOpenDeepLink}
            block
          >
            Auto-Connect in App
          </Button>
        </div>

        <div className="kn-app-card">
          <div className="kn-app-card-head">
            <Typography.Text strong>
              <MobileOutlined style={{ color: '#a855f7', marginInlineEnd: 6 }} />
              Quick Install PWA
            </Typography.Text>
            <Tag color="purple" style={{ margin: 0 }}>iOS &amp; PC</Tag>
          </div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            نصب فوری پنل به صورت اپلیکیشن تمام‌صفحه روی آیفون، اندروید و کامپیوتر بدون نیاز به دانلود فایل.
          </Typography.Text>

          {deferredInstallPrompt ? (
            <Button
              type="primary"
              icon={<MobileOutlined />}
              onClick={handleInstallPwa}
              block
              style={{ marginTop: 'auto' }}
            >
              Install App (PWA)
            </Button>
          ) : (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 6,
                padding: '10px 12px',
                borderRadius: 10,
                background: 'rgba(128,128,128,0.06)',
                border: '1px solid rgba(128,128,128,0.14)',
                fontSize: 12,
                marginTop: 'auto',
              }}
            >
              <div>
                <Typography.Text strong>Android (Chrome):</Typography.Text>{' '}
                <Typography.Text type="secondary">Menu ⋮ → Install app</Typography.Text>
              </div>
              <div>
                <Typography.Text strong>iPhone (Safari):</Typography.Text>{' '}
                <Typography.Text type="secondary">Share ↑ → Add to Home Screen</Typography.Text>
              </div>
            </div>
          )}
        </div>
      </div>
    </Modal>
  );
}
