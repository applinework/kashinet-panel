import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Checkbox, Modal, Select } from 'antd';
import { DownloadOutlined, UploadOutlined } from '@ant-design/icons';

import { HttpUtil, PromiseUtil } from '@/utils';
import './BackupModal.css';

interface BusyEvent {
  busy: boolean;
  tip?: string;
}

interface BackupModalProps {
  open: boolean;
  basePath: string;
  onClose: () => void;
  onBusy: (e: BusyEvent) => void;
}

export default function BackupModal({ open, basePath: _basePath, onClose, onBusy }: BackupModalProps) {
  const { t } = useTranslation();
  const isPostgres = window.X_UI_DB_TYPE === 'postgres';
  const [pgMode, setPgMode] = useState<'replace' | 'merge'>('replace');
  const [pgImportInbounds, setPgImportInbounds] = useState<boolean>(true);
  const [pgLog, setPgLog] = useState<string>('');

  function exportDb() {
    window.location.href = (window.X_UI_BASE_PATH || '') + 'panel/api/server/getDb';
  }

  function exportSanaeiDb() {
    window.location.href = (window.X_UI_BASE_PATH || '') + 'panel/api/server/getSanaeiDb';
  }

  function exportMigration() {
    window.location.href = (window.X_UI_BASE_PATH || '') + 'panel/api/server/getMigration';
  }

  function importDb() {
    const fileInput = document.createElement('input');
    fileInput.type = 'file';
    fileInput.accept = '.dump,.db';
    fileInput.addEventListener('change', async (e) => {
      const dbFile = (e.target as HTMLInputElement).files?.[0];
      if (!dbFile) return;

      const formData = new FormData();
      formData.append('db', dbFile);

      onClose();
      onBusy({ busy: true, tip: `${t('pages.index.importDatabase')}…` });

      const upload = await HttpUtil.post('/panel/api/server/importDB', formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      });
      if (!upload?.success) {
        onBusy({ busy: false });
        return;
      }

      onBusy({ busy: true, tip: `${t('pages.settings.restartPanel')}…` });
      const restart = await HttpUtil.post('/panel/api/setting/restartPanel');
      if (restart?.success) {
        await PromiseUtil.sleep(5000);
        window.location.reload();
      } else {
        onBusy({ busy: false });
      }
    });
    fileInput.click();
  }

  function importPasarGuard() {
    const fileInput = document.createElement('input');
    fileInput.type = 'file';
    fileInput.accept = '.zip,.gz,.tgz,.sql,.db,.sqlite,.sqlite3';
    fileInput.addEventListener('change', async (e) => {
      const pgFile = (e.target as HTMLInputElement).files?.[0];
      if (!pgFile) return;

      const formData = new FormData();
      formData.append('file', pgFile);
      formData.append('mode', pgMode);
      formData.append('migrateSettings', 'true');
      formData.append('importInbounds', String(pgImportInbounds));

      const sizeMb = (pgFile.size / (1024 * 1024)).toFixed(2);
      setPgLog(`Selected: ${pgFile.name} (${sizeMb} MB), mode=${pgMode}\nUploading to /panel/api/server/importPasarGuard...`);
      onBusy({ busy: true, tip: 'Importing PasarGuard backup…' });

      try {
        const upload = await HttpUtil.post('/panel/api/server/importPasarGuard', formData, {
          headers: { 'Content-Type': 'multipart/form-data' },
        });
        if (!upload?.success) {
          setPgLog((prev) => `${prev}\nServer error: ${upload?.msg || JSON.stringify(upload)}`);
          onBusy({ busy: false });
          return;
        }

        setPgLog((prev) => `${prev}\nSuccess!\n${JSON.stringify(upload.obj, null, 2)}`);
        onBusy({ busy: true, tip: `${t('pages.settings.restartPanel')}…` });
        await PromiseUtil.sleep(5000);
        window.location.reload();
      } catch (err: unknown) {
        const e = err as { message?: string; status?: number; response?: { data?: unknown } };
        setPgLog(
          (prev) =>
            `${prev}\nFetch error: ${e?.message || String(err)}${e?.status ? ` (HTTP ${e.status})` : ''}${e?.response?.data ? `\nResponse: ${JSON.stringify(e.response.data)}` : ''}`,
        );
        onBusy({ busy: false });
      }
    });
    fileInput.click();
  }

  return (
    <Modal
      open={open}
      title={t('pages.index.backupTitle')}
      footer={null}
      onCancel={onClose}
    >
      {isPostgres && (
        <div className="backup-description" style={{ marginBottom: 16 }}>
          {t('pages.index.backupPostgresNote')}
        </div>
      )}
      <div className="backup-list">
        <div className="backup-item">
          <div className="backup-meta">
            <div className="backup-title">{t('pages.index.exportDatabase')} (Reseller Panel)</div>
            <div className="backup-description">
              {isPostgres ? t('pages.index.exportDatabasePgDesc') : 'Full backup including all Admins, Roles, Nodes, Inbounds & Clients.'}
            </div>
          </div>
          <Button type="primary" aria-label={t('pages.index.exportDatabase')} onClick={exportDb} icon={<DownloadOutlined />} />
        </div>

        {!isPostgres && (
          <div className="backup-item">
            <div className="backup-meta">
              <div className="backup-title">Export for Standard 3x-ui (Sanaei)</div>
              <div className="backup-description">
                Clean x-ui-sanaei.db backup (Owner + Inbounds + Clients + Traffic) ready to restore directly on standard 3x-ui.
              </div>
            </div>
            <Button aria-label="Export for Standard 3x-ui" onClick={exportSanaeiDb} icon={<DownloadOutlined />} />
          </div>
        )}

        {!isPostgres && (
          <div className="backup-item">
            <div className="backup-meta">
              <div className="backup-title">Import 3x-ui (Sanaei) Backup (.db)</div>
              <div className="backup-description">
                Import a standard 3x-ui (MHSanaei) x-ui.db backup — auto-migrates inbounds &amp; clients cleanly on restart.
              </div>
            </div>
            <Button aria-label="Import 3x-ui Backup" onClick={importDb} icon={<UploadOutlined />} />
          </div>
        )}

        {isPostgres && (
          <div className="backup-item">
            <div className="backup-meta">
              <div className="backup-title">{t('pages.index.migrationDownload')}</div>
              <div className="backup-description">{t('pages.index.migrationDownloadPgDesc')}</div>
            </div>
            <Button type="primary" aria-label={t('pages.index.migrationDownload')} onClick={exportMigration} icon={<DownloadOutlined />} />
          </div>
        )}

        {!isPostgres && (
          <div className="backup-item">
            <div className="backup-meta">
              <div className="backup-title">Import PasarGuard Backup (.zip / .sql / .db)</div>
              <div className="backup-description">
                Migrate PasarGuard admins, roles, groups &amp; users directly (preserves bcrypt hashes, UUIDs, traffic &amp; on_hold expiry).
              </div>
              <Select
                size="small"
                value={pgMode}
                onChange={(v) => setPgMode(v)}
                style={{ marginTop: 8, width: 220 }}
                options={[
                  { value: 'replace', label: 'Clean Replace (add new nodes later)' },
                  { value: 'merge', label: 'Merge with existing users/admins' },
                ]}
              />
              <div style={{ marginTop: 8 }}>
                <Checkbox checked={pgImportInbounds} onChange={(e) => setPgImportInbounds(e.target.checked)}>
                  Import Inbounds &amp; Hosts (per-admin &amp; per-user separation)
                </Checkbox>
              </div>
            </div>
            <Button type="primary" aria-label="Import PasarGuard Backup" onClick={importPasarGuard} icon={<UploadOutlined />} />
          </div>
        )}

        <div className="backup-item">
          <div className="backup-meta">
            <div className="backup-title">{t('pages.index.importDatabase')}</div>
            <div className="backup-description">
              {isPostgres ? t('pages.index.importDatabasePgDesc') : t('pages.index.importDatabaseDesc')}
            </div>
          </div>
          <Button type="primary" aria-label={t('pages.index.importDatabase')} onClick={importDb} icon={<UploadOutlined />} />
        </div>
      </div>
      {pgLog && (
        <pre
          style={{
            marginTop: 12,
            padding: 10,
            borderRadius: 6,
            background: '#0f172a',
            color: '#e2e8f0',
            fontSize: 12,
            maxHeight: 200,
            overflow: 'auto',
            whiteSpace: 'pre-wrap',
            direction: 'ltr',
            textAlign: 'left',
          }}
        >
          {pgLog}
        </pre>
      )}
    </Modal>
  );
}
