import '@/pg-ui/styles/pasarguard.css'
import { useState } from 'react';
import { Button, Input, Modal, Select, Space, Switch, Tag, Typography } from 'antd';
import { CopyOutlined, DatabaseOutlined, DownloadOutlined, KeyOutlined, LinkOutlined } from '@ant-design/icons';
import { HttpUtil } from '@/utils';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { useForm } from 'react-hook-form';
import PageHeader from '@/pg-ui/components/layout/page-header'
import { Separator } from '@/pg-ui/components/ui/separator';
import { toast } from 'sonner';
import AdminsTable from '@/pg-ui/features/admins/components/admins-table'
import AdminModal from '@/pg-ui/features/admins/dialogs/admin-modal'
import { adminFormDefaultValues, adminFormSchema, adminPermissionOverridesDefaultValues } from '@/pg-ui/features/admins/forms/admin-form';
import type { AdminFormValuesInput } from '@/pg-ui/features/admins/forms/admin-form';
import { useModifyAdminById, useRemoveAdminById, useResetAdminUsageById } from '@/pg-ui/service/api';
import type { AdminDetails } from '@/pg-ui/service/api'
import AdminsStatistics from '@/pg-ui/features/admins/components/admin-statistics'
import { zodResolver } from '@hookform/resolvers/zod';
import useDynamicErrorHandler from '@/pg-ui/hooks/use-dynamic-errors'
import { removeAdminFromAdminsCache, upsertAdminInAdminsCache } from '@/pg-ui/utils/adminsCache';
import { useQueryClient } from '@tanstack/react-query';
import { useGetRolesSimple } from '@/pg-ui/service/api';
import { useAdmin } from '@/pg-ui/hooks/use-admin';
import { hasPermission } from '@/pg-ui/utils/rbac';

export default function AdminsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { admin: currentAdmin } = useAdmin()
  const canCreateAdmins = hasPermission(currentAdmin, 'admins', 'create')
  const canUpdateAdmins = hasPermission(currentAdmin, 'admins', 'update')
  const [editingAdmin, setEditingAdmin] = useState<Partial<AdminDetails> | null>(null)
  const [isDialogOpen, setIsDialogOpen] = useState(false)
  const [adminCounts, setAdminCounts] = useState<{ total: number; active: number; disabled: number; limited: number } | null>(null)
  const [syncOpen, setSyncOpen] = useState(false)
  const [syncLoading, setSyncLoading] = useState(false)
  const [syncAdmins, setSyncAdmins] = useState<{ id: number; username: string }[]>([])
  const [syncInbounds, setSyncInbounds] = useState<{ id: number; remark: string; port: number; protocol: string }[]>([])
  const [syncAdminId, setSyncAdminId] = useState<number | null>(null)
  const [syncInboundIds, setSyncInboundIds] = useState<number[]>([])
  const [botTokenOpen, setBotTokenOpen] = useState(false)
  const [botTokenLoading, setBotTokenLoading] = useState(false)
  const [botTokenAdminId, setBotTokenAdminId] = useState<number | null>(null)
  const [issuedBotToken, setIssuedBotToken] = useState<string>('')
  const [backupModalOpen, setBackupModalOpen] = useState(false)
  const [backupLoading, setBackupLoading] = useState(false)
  const [backupAdmins, setBackupAdmins] = useState<{ id: number; username: string; roleSlug?: string; canDownloadBackup?: boolean; backupRequestStatus?: string }[]>([])
  const [backupAdminId, setBackupAdminId] = useState<number | null>(null)

  const openBackupModal = async () => {
    setBackupModalOpen(true)
    try {
      const res = await HttpUtil.get<{ id: number; username: string; roleSlug?: string; canDownloadBackup?: boolean; backupRequestStatus?: string }[]>(
        '/panel/api/admins/list',
        undefined,
        { silent: true },
      )
      if (res?.success && Array.isArray(res.obj)) {
        setBackupAdmins(res.obj)
      }
    } catch {
      // ignore
    }
  }

  const selectedBackupAdmin = backupAdmins.find((a) => a.id === backupAdminId) ?? null

  const toggleBackupApproval = async (enabled: boolean) => {
    if (!backupAdminId) return
    setBackupLoading(true)
    try {
      const res = await HttpUtil.post<{ id: number; canDownloadBackup: boolean }>(
        `/panel/api/admins/backupPermission/${backupAdminId}`,
        { enabled },
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      )
      if (res?.success) {
        setBackupAdmins((prev) =>
          prev.map((a) => (a.id === backupAdminId ? { ...a, canDownloadBackup: enabled } : a)),
        )
        queryClient.invalidateQueries({ queryKey: ['pg-ui', 'admins'] })
        toast.success(
          enabled
            ? `DB backup download approved for "${selectedBackupAdmin?.username ?? `#${backupAdminId}`}"`
            : `DB backup download revoked for "${selectedBackupAdmin?.username ?? `#${backupAdminId}`}"`,
        )
      } else {
        toast.error(res?.msg || 'Failed to update backup permission')
      }
    } finally {
      setBackupLoading(false)
    }
  }

  const downloadSelectedAdminBackup = () => {
    if (!backupAdminId) {
      toast.error('Please select an admin.')
      return
    }
    window.location.href = `${window.X_UI_BASE_PATH || ''}panel/api/admins/backup/${backupAdminId}`
  }

  const openBotTokenModal = async () => {
    setBotTokenOpen(true)
    setIssuedBotToken('')
    if (syncAdmins.length === 0) {
      try {
        const adminsRes = await HttpUtil.get<{ id: number; username: string }[]>('/panel/api/admins/list', undefined, { silent: true })
        if (adminsRes?.success && Array.isArray(adminsRes.obj)) setSyncAdmins(adminsRes.obj)
      } catch {
        // ignore
      }
    }
  }

  const issueAdminBotToken = async () => {
    if (!botTokenAdminId) {
      toast.error('Please select an admin.')
      return
    }
    setBotTokenLoading(true)
    try {
      const res = await HttpUtil.post<{ token?: string }>(
        `/panel/api/admins/botToken/${botTokenAdminId}`,
        {},
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      )
      if (res?.success && res.obj?.token) {
        setIssuedBotToken(res.obj.token)
        toast.success('Dedicated Bot API Token generated!')
      }
    } finally {
      setBotTokenLoading(false)
    }
  }

  const openSyncModal = async () => {
    setSyncOpen(true)
    try {
      const [adminsRes, inboundsRes] = await Promise.all([
        HttpUtil.get<{ id: number; username: string }[]>('/panel/api/admins/list', undefined, { silent: true }),
        HttpUtil.get<{ id: number; remark: string; port: number; protocol: string }[]>('/panel/api/inbounds/options', undefined, { silent: true }),
      ])
      if (adminsRes?.success && Array.isArray(adminsRes.obj)) setSyncAdmins(adminsRes.obj)
      if (inboundsRes?.success && Array.isArray(inboundsRes.obj)) setSyncInbounds(inboundsRes.obj)
    } catch {
      // ignore
    }
  }

  const runAdminInboundSync = async (action: 'attach' | 'detach') => {
    if (!syncAdminId || syncInboundIds.length === 0) {
      toast.error('Please select an admin and at least one inbound.')
      return
    }
    setSyncLoading(true)
    try {
      const res = await HttpUtil.post<{ count: number; roleUpdated?: boolean; roleName?: string }>(
        `/panel/api/admins/users/syncInbounds/${syncAdminId}`,
        { inboundIds: syncInboundIds, action },
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      )
      if (res?.success) {
        if (res.obj?.roleUpdated) {
          queryClient.invalidateQueries({ queryKey: ['pg-ui', 'roles'] })
        }
        const roleNote =
          action === 'attach' && res.obj?.roleUpdated && res.obj?.roleName
            ? ` (also added to role "${res.obj.roleName}")`
            : ''
        toast.success(
          action === 'attach'
            ? `Applied to ${res.obj?.count ?? 0} clients of this admin${roleNote}!`
            : `Detached from ${res.obj?.count ?? 0} clients of this admin!`,
        )
        setSyncOpen(false)
        setSyncInboundIds([])
      } else {
        toast.error(res?.msg || 'Failed to sync inbounds')
      }
    } finally {
      setSyncLoading(false)
    }
  }
  const form = useForm<AdminFormValuesInput>({
    resolver: zodResolver(adminFormSchema),
    defaultValues: adminFormDefaultValues,
  })

  const removeAdminMutation = useRemoveAdminById()
  const modifyAdminMutation = useModifyAdminById()
  const rolesQuery = useGetRolesSimple({ query: { enabled: canUpdateAdmins } })
  const resetUsageMutation = useResetAdminUsageById()
  const handleError = useDynamicErrorHandler()

  const getAdminId = (admin: AdminDetails) => {
    if (admin.id == null) {
      toast.error(t('error', { defaultValue: 'Error' }), {
        description: t('admins.missingId', {
          name: admin.username,
          defaultValue: 'Admin "{name}" is missing an id in the current response.',
        }),
      })
      return null
    }

    return admin.id
  }

  const isAdminDisabled = (admin: AdminDetails) => (admin.status || (admin.is_disabled ? 'disabled' : 'active')) === 'disabled'

  const handleDelete = async (admin: AdminDetails) => {
    const adminId = getAdminId(admin)
    if (adminId == null) return

    try {
      await removeAdminMutation.mutateAsync({
        adminId,
      })
      toast.success(t('success', { defaultValue: 'Success' }), {
        description: t('admins.deleteSuccess', {
          name: admin.username,
          defaultValue: 'Admin «{{name}}» has been deleted successfully',
        }),
      })
      removeAdminFromAdminsCache(queryClient, adminId)
    } catch (error) {
      handleError({
        error,
        fields: [],
        form,
        contextKey: 'admins',
      })
    }
  }

  const handleToggleStatus = async (admin: AdminDetails) => {
    const adminId = getAdminId(admin)
    if (adminId == null) return

    try {
      const disabled = isAdminDisabled(admin)
      const updatedAdmin = await modifyAdminMutation.mutateAsync({
        adminId,
        data: {
          status: disabled ? 'active' : 'disabled',
          discord_webhook: admin.discord_webhook,
          sub_template: admin.sub_template,
          telegram_id: admin.telegram_id,
          support_url: admin.support_url,
          profile_title: admin.profile_title,
          sub_domain: admin.sub_domain,
          note: admin.note,
        },
      })
      upsertAdminInAdminsCache(queryClient, updatedAdmin, { allowInsert: true })

      toast.success(t('success', { defaultValue: 'Success' }), {
        description: t(disabled ? 'admins.enableSuccess' : 'admins.disableSuccess', {
          name: admin.username,
          defaultValue: `Admin "{name}" has been ${disabled ? 'enabled' : 'disabled'} successfully`,
        }),
      })
    } catch (error: any) {
      const status = error?.status ?? error?.response?.status
      const backendDetail = error?.data?.detail ?? error?.response?._data?.detail ?? error?.response?.data?.detail
      const disabled = isAdminDisabled(admin)
      const defaultDescription = t(disabled ? 'admins.enableFailed' : 'admins.disableFailed', {
        name: admin.username,
        defaultValue: `Failed to ${disabled ? 'enable' : 'disable'} admin "{name}"`,
      })

      toast.error(t('error', { defaultValue: 'Error' }), {
        description: status === 403 && typeof backendDetail === 'string' && backendDetail.trim().length > 0 ? backendDetail : defaultDescription,
      })
    }
  }

  const getRoleIdForAdmin = (admin: AdminDetails) => {
    const roleName = admin.role?.name
    if (admin.role?.is_owner || roleName === 'owner') return 1
    if (admin.role?.id != null) return admin.role.id
    const roleId = rolesQuery.data?.roles.find(role => role.name === roleName)?.id
    if (roleId != null) return roleId
    if (roleName === 'administrator') return 2
    return 3
  }

  const handleEdit = (admin: AdminDetails) => {
    if (!canUpdateAdmins) return

    const roleId = getRoleIdForAdmin(admin)
    setEditingAdmin(admin)
    form.reset({
      username: admin.username,
      role_id: roleId,
      status: (admin.status || (admin.is_disabled ? 'disabled' : 'active')) === 'disabled' ? 'disabled' : 'active',
      data_limit: admin.data_limit ?? null,
      is_disabled: admin.status === 'disabled' || admin.is_disabled || undefined,
      discord_webhook: admin.discord_webhook || '',
      sub_template: admin.sub_template || '',
      telegram_id: admin.telegram_id == null || admin.telegram_id === '' ? undefined : Number(admin.telegram_id),
      support_url: admin.support_url || '',
      profile_title: admin.profile_title || '',
      sub_domain: admin.sub_domain || '',
      note: admin.note || '',
      password: undefined,
      permission_overrides: {
        ...adminPermissionOverridesDefaultValues,
        ...(admin.permission_overrides
          ? (() => {
              const { expire_min, expire_max, on_hold_timeout_min, on_hold_timeout_max, ...rest } = admin.permission_overrides
              return {
                ...rest,
                expire_days_min: expire_min == null ? null : Math.round(Number(expire_min) / 86_400),
                expire_days_max: expire_max == null ? null : Math.round(Number(expire_max) / 86_400),
                on_hold_timeout_days_min: on_hold_timeout_min == null ? null : Math.round(Number(on_hold_timeout_min) / 86_400),
                on_hold_timeout_days_max: on_hold_timeout_max == null ? null : Math.round(Number(on_hold_timeout_max) / 86_400),
              }
            })()
          : {}),
      },
      notification_enable: admin.notification_enable || {
        create: false,
        modify: false,
        delete: false,
        status_change: false,
        reset_data_usage: false,
        data_reset_by_next: false,
        subscription_revoked: false,
      },
    })
    setIsDialogOpen(true)
  }

  const resetUsage = async (admin: AdminDetails) => {
    const adminId = getAdminId(admin)
    if (adminId == null) return

    try {
      const updatedAdmin = await resetUsageMutation.mutateAsync({
        adminId,
      })
      upsertAdminInAdminsCache(queryClient, updatedAdmin, { allowInsert: true })

      toast.success(t('success', { defaultValue: 'Success' }), {
        description: t('admins.resetUsageSuccess', {
          name: admin.username,
          defaultValue: `Admin "{name}" user usage has been reset successfully`,
        }),
      })
    } catch (error) {
      toast.error(t('error', { defaultValue: 'Error' }), {
        description: t('admins.resetUsageFailed', {
          name: admin.username,
          defaultValue: `Failed to reset admin "{name}" user usage`,
        }),
      })
    }
  }

  return (
    <div className="flex w-full flex-col items-start gap-2">
      <div className="animate-fade-in w-full transform-gpu" style={{ animationDuration: '400ms' }}>
        <PageHeader
          title="admins.title"
          description="admins.description"
          buttonIcon={Plus}
          buttonText={canCreateAdmins ? 'admins.createAdmin' : undefined}
          onButtonClick={
            canCreateAdmins
              ? () => {
                  setEditingAdmin(null)
                  form.reset(adminFormDefaultValues)
                  setIsDialogOpen(true)
                }
              : undefined
          }
        />
        <Separator />
      </div>

      <div className="w-full px-4 pt-2">
        <div className="animate-slide-up transform-gpu" style={{ animationDuration: '500ms', animationDelay: '100ms', animationFillMode: 'both' }}>
          <AdminsStatistics counts={adminCounts} />
        </div>

        {canUpdateAdmins && (
          <div style={{ display: 'flex', justifyContent: 'flex-end', flexWrap: 'wrap', gap: 8, marginBottom: 10 }}>
            <Button icon={<DatabaseOutlined />} onClick={openBackupModal}>
              Reseller DB Backup
            </Button>
            <Button icon={<KeyOutlined />} onClick={openBotTokenModal}>
              Admin Bot API Token
            </Button>
            <Button type="primary" icon={<LinkOutlined />} onClick={openSyncModal}>
              Sync Inbounds to Admin Clients
            </Button>
          </div>
        )}

        <div className="animate-slide-up transform-gpu" style={{ animationDuration: '500ms', animationDelay: '250ms', animationFillMode: 'both' }}>
          <AdminsTable onEdit={handleEdit} onDelete={handleDelete} onToggleStatus={handleToggleStatus} onResetUsage={resetUsage} onTotalAdminsChange={setAdminCounts} />
        </div>

        <Modal
          open={syncOpen}
          title="Sync Inbounds to All Clients of an Admin"
          onCancel={() => setSyncOpen(false)}
          footer={null}
          destroyOnHidden
        >
          <Typography.Paragraph type="secondary" style={{ marginTop: 0 }}>
            Select an admin and one or more inbounds to automatically attach or detach them across all clients owned by that admin. When attaching, selected inbounds are also added to the admin&apos;s role if not already defined.
          </Typography.Paragraph>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div>
              <Typography.Text strong>Admin:</Typography.Text>
              <Select
                showSearch
                optionFilterProp="label"
                style={{ width: '100%', marginTop: 4 }}
                placeholder="Select admin..."
                value={syncAdminId}
                onChange={(v) => setSyncAdminId(v)}
                options={syncAdmins.map((a) => ({ value: a.id, label: `${a.username} (#${a.id})` }))}
              />
            </div>
            <div>
              <Typography.Text strong>Inbounds:</Typography.Text>
              <Select
                mode="multiple"
                showSearch
                optionFilterProp="label"
                style={{ width: '100%', marginTop: 4 }}
                placeholder="Select inbound(s)..."
                value={syncInboundIds}
                onChange={(vals) => setSyncInboundIds(vals)}
                options={syncInbounds.map((ib) => ({
                  value: ib.id,
                  label: `${ib.remark || `#${ib.id}`} (${ib.protocol} :${ib.port})`,
                }))}
              />
            </div>
            <Space style={{ width: '100%', justifyContent: 'flex-end', marginTop: 8 }}>
              <Button danger loading={syncLoading} onClick={() => runAdminInboundSync('detach')}>
                Detach from Admin Clients
              </Button>
              <Button type="primary" loading={syncLoading} onClick={() => runAdminInboundSync('attach')}>
                Apply to All Admin Clients
              </Button>
            </Space>
          </div>
        </Modal>

        <Modal
          open={backupModalOpen}
          title="Reseller Database Backup & Approval"
          onCancel={() => setBackupModalOpen(false)}
          footer={null}
          destroyOnHidden
        >
          <Typography.Paragraph type="secondary" style={{ marginTop: 0 }}>
            Select a reseller to download an isolated SQLite backup containing only their clients and sanitized inbounds, or approve/revoke their permission to download it themselves.
          </Typography.Paragraph>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div>
              <Typography.Text strong>Admin / Reseller:</Typography.Text>
              <Select
                showSearch
                optionFilterProp="label"
                style={{ width: '100%', marginTop: 4 }}
                placeholder="Select admin..."
                value={backupAdminId}
                onChange={(v) => setBackupAdminId(v)}
                options={backupAdmins.map((a) => ({
                  value: a.id,
                  label: `${a.username} (#${a.id})${a.roleSlug === 'owner' ? ' • Owner' : a.canDownloadBackup ? ' • Approved' : a.backupRequestStatus === 'pending' ? ' • Pending' : ' • Locked'}`,
                }))}
              />
            </div>

            {selectedBackupAdmin && selectedBackupAdmin.roleSlug !== 'owner' && (
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  padding: '10px 12px',
                  borderRadius: 8,
                  border: '1px solid rgba(128,128,128,0.2)',
                }}
              >
                <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                  <Typography.Text strong>Allow reseller self-backup</Typography.Text>
                  <Tag
                    color={selectedBackupAdmin.canDownloadBackup ? 'green' : 'default'}
                    style={{ width: 'fit-content', margin: 0 }}
                  >
                    {selectedBackupAdmin.canDownloadBackup ? 'Approved' : 'Not Approved'}
                  </Tag>
                </div>
                <Switch
                  checked={Boolean(selectedBackupAdmin.canDownloadBackup)}
                  loading={backupLoading}
                  onChange={toggleBackupApproval}
                />
              </div>
            )}

            <Button
              type="primary"
              icon={<DownloadOutlined />}
              disabled={!backupAdminId}
              onClick={downloadSelectedAdminBackup}
              block
            >
              Download Isolated DB Backup
            </Button>
          </div>
        </Modal>

        <Modal
          open={botTokenOpen}
          title="Dedicated Admin Bot API Token (Scoped & Quota-Enforced)"
          onCancel={() => setBotTokenOpen(false)}
          footer={null}
          destroyOnHidden
        >
          <Typography.Paragraph type="secondary" style={{ marginTop: 0 }}>
            Generate a dedicated delegated API token for any admin to connect their Telegram bot. Every client created via this token is automatically owned by that admin and strictly deducted from their quota.
          </Typography.Paragraph>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div>
              <Typography.Text strong>Admin:</Typography.Text>
              <Select
                showSearch
                optionFilterProp="label"
                style={{ width: '100%', marginTop: 4 }}
                placeholder="Select admin..."
                value={botTokenAdminId}
                onChange={(v) => {
                  setBotTokenAdminId(v)
                  setIssuedBotToken('')
                }}
                options={syncAdmins.map((a) => ({ value: a.id, label: `${a.username} (#${a.id})` }))}
              />
            </div>
            <Button type="primary" icon={<KeyOutlined />} loading={botTokenLoading} onClick={issueAdminBotToken} block>
              Generate Dedicated Bot API Token
            </Button>
            {issuedBotToken && (
              <div>
                <Typography.Text strong>Bearer Token (shown once — copy now):</Typography.Text>
                <Input.TextArea
                  readOnly
                  rows={2}
                  value={issuedBotToken}
                  style={{ fontFamily: 'monospace', fontSize: 12, marginTop: 4, marginBottom: 8 }}
                />
                <Button
                  icon={<CopyOutlined />}
                  onClick={async () => {
                    await navigator.clipboard.writeText(issuedBotToken)
                    toast.success('Bot API Token copied!')
                  }}
                  block
                >
                  Copy Bot API Token
                </Button>
              </div>
            )}
          </div>
        </Modal>

        {(canCreateAdmins || canUpdateAdmins) && (
          <AdminModal
            isDialogOpen={isDialogOpen}
            onOpenChange={open => {
              if (open && editingAdmin && !canUpdateAdmins) return
              if (open && !editingAdmin && !canCreateAdmins) return
              if (!open) {
                setEditingAdmin(null)
                form.reset(adminFormDefaultValues)
              }
              setIsDialogOpen(open)
            }}
            form={form}
            editingAdmin={!!editingAdmin}
            editingAdminId={editingAdmin?.id}
          />
        )}
      </div>
    </div>
  )
}
