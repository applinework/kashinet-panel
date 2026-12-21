import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Checkbox, Modal, Select, Tag } from 'antd';
import { CheckCircleOutlined, DownloadOutlined, SwapOutlined, UploadOutlined } from '@ant-design/icons';

import { HttpUtil, PromiseUtil } from '@/utils';
import './BackupModal.css';

interface PasarGuardAdminSummary {
  username: string;
  role: string;
  isOwner: boolean;
  userCount: number;
}

interface PasarGuardReport {
  sourceType: string;
  mode: string;
  rolesMatched: number;
  rolesInserted: number;
  adminsInserted: number;
  adminsSkipped: number;
  groupsInserted: number;
  inboundsInserted: number;
  hostsInserted: number;
  clientInboundsLinked: number;
  usersInserted: number;
  usersSkipped: number;
  onHoldCount: number;
  settingsMigrated: number;
  admins?: PasarGuardAdminSummary[];
}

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
  const [pgStatus, setPgStatus] = useState<string>('');
  const [pgError, setPgError] = useState<string>('');
  const [pgReport, setPgReport] = useState<PasarGuardReport | null>(null);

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
      setPgError('');
      setPgReport(null);
      setPgStatus(`Uploading ${pgFile.name} (${sizeMb} MB)…`);
      onBusy({ busy: true, tip: `Importing ${pgFile.name}…` });

      try {
        const upload = await HttpUtil.post('/panel/api/server/importPasarGuard', formData, {
          headers: { 'Content-Type': 'multipart/form-data' },
        });
        if (!upload?.success) {
          setPgStatus('');
          setPgError(upload?.msg || 'Import failed');
          onBusy({ busy: false });
          return;
        }

        setPgStatus('');
        setPgReport(upload.obj as PasarGuardReport);
        onBusy({ busy: true, tip: `${t('pages.settings.restartPanel')}…` });
        await PromiseUtil.sleep(5000);
        window.location.reload();
      } catch (err: unknown) {
        const e = err as { message?: string; status?: number };
        setPgStatus('');
        setPgError(`${e?.message || String(err)}${e?.status ? ` (HTTP ${e.status})` : ''}`);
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
      width={560}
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

      {!isPostgres && (
        <div className="pg-import-card">
          <div className="pg-import-header">
            <div className="backup-title">
              <SwapOutlined style={{ marginInlineEnd: 6 }} />
              PasarGuard Migration
            </div>
            <Tag color="processing">.zip / .tar.gz / .sql / .db</Tag>
          </div>
          <div className="backup-description">
            Migrate admins (bcrypt), roles, groups &amp; users with exact ownership, traffic &amp; on_hold expiry.
          </div>

          <div className="pg-import-controls">
            <Select
              size="small"
              value={pgMode}
              onChange={(v) => setPgMode(v)}
              style={{ minWidth: 220 }}
              options={[
                { value: 'replace', label: 'Clean Replace (add new nodes later)' },
                { value: 'merge', label: 'Merge with existing users/admins' },
              ]}
            />
            <Button type="primary" icon={<UploadOutlined />} onClick={importPasarGuard}>
              Upload Backup
            </Button>
          </div>

          <div style={{ marginTop: 8 }}>
            <Checkbox checked={pgImportInbounds} onChange={(e) => setPgImportInbounds(e.target.checked)}>
              Import Inbounds &amp; Hosts (per-admin &amp; per-user separation)
            </Checkbox>
          </div>

          {pgStatus && (
            <Alert style={{ marginTop: 10 }} type="info" showIcon message={pgStatus} />
          )}

          {pgError && (
            <Alert style={{ marginTop: 10 }} type="error" showIcon message="Import failed" description={pgError} />
          )}

          {pgReport && (
            <>
              <Alert
                style={{ marginTop: 10 }}
                type="success"
                showIcon
                icon={<CheckCircleOutlined />}
                message="Migration completed — restarting panel…"
              />
              <div className="pg-import-stats">
                <div className="pg-stat-box">
                  <div className="pg-stat-val">{pgReport.adminsInserted}</div>
                  <div className="pg-stat-lbl">Admins</div>
                </div>
                <div className="pg-stat-box">
                  <div className="pg-stat-val">{pgReport.usersInserted}</div>
                  <div className="pg-stat-lbl">Users</div>
                </div>
                <div className="pg-stat-box">
                  <div className="pg-stat-val">{pgReport.onHoldCount}</div>
                  <div className="pg-stat-lbl">On-Hold</div>
                </div>
                <div className="pg-stat-box">
                  <div className="pg-stat-val">{pgReport.inboundsInserted}</div>
                  <div className="pg-stat-lbl">Inbounds</div>
                </div>
                <div className="pg-stat-box">
                  <div className="pg-stat-val">{pgReport.hostsInserted}</div>
                  <div className="pg-stat-lbl">Hosts</div>
                </div>
                <div className="pg-stat-box">
                  <div className="pg-stat-val">{pgReport.clientInboundsLinked}</div>
                  <div className="pg-stat-lbl">Links</div>
                </div>
              </div>
              {pgReport.admins && pgReport.admins.length > 0 && (
                <div className="pg-import-admins">
                  {pgReport.admins.slice(0, 24).map((a) => (
                    <Tag key={a.username} color={a.isOwner ? 'gold' : 'default'}>
                      {a.username}: {a.userCount}
                    </Tag>
                  ))}
                  {pgReport.admins.length > 24 && (
                    <Tag>+{pgReport.admins.length - 24} more</Tag>
                  )}
                </div>
              )}
            </>
          )}
        </div>
      )}
    </Modal>
  );
}
