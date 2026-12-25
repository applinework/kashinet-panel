import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Col,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  message,
} from 'antd';
import {
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  StopOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import { HttpUtil } from '@/utils';

interface OpenVpnOutboundOption {
  id: number;
  tag: string;
  remark: string;
  status: string;
}

interface OpenVpnInboundRow {
  id: number;
  tag: string;
  remark: string;
  enabled: boolean;
  listen: string;
  port: number;
  proto: 'udp' | 'tcp';
  shareAddrStrategy: 'default' | 'listen' | 'custom';
  shareAddr: string;
  sharePort: number;
  backupEndpoints: string;
  cfZoneId: string;
  cfRecordName: string;
  hasCfToken: boolean;
  subnet: string;
  dns1: string;
  dns2: string;
  outboundTag: string;
  interfaceName: string;
  status: string;
  lastError: string;
  clientCount: number;
}

interface OpenVpnClientRow {
  id: number;
  inboundId: number;
  name: string;
  subToken?: string;
  remark: string;
  enabled: boolean;
  expiryTime: number;
  totalBytes: number;
}

interface ApiMsg<T = unknown> {
  success?: boolean;
  msg?: string;
  obj?: T;
}

const JSON_OPTS = { headers: { 'Content-Type': 'application/json' }, silent: true };

interface OpenVpnInboundModalProps {
  open: boolean;
  onClose: () => void;
}

export default function OpenVpnInboundModal({ open, onClose }: OpenVpnInboundModalProps) {
  const { i18n } = useTranslation();
  const isFa = (i18n.language || '').toLowerCase().startsWith('fa');
  const L = (fa: string, en: string) => (isFa ? fa : en);
  const [messageApi, messageContextHolder] = message.useMessage();

  const [loading, setLoading] = useState(false);
  const [rows, setRows] = useState<OpenVpnInboundRow[]>([]);
  const [outbounds, setOutbounds] = useState<OpenVpnOutboundOption[]>([]);
  const [installed, setInstalled] = useState(true);
  const [actionId, setActionId] = useState<number | null>(null);

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<OpenVpnInboundRow | null>(null);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm();
  const shareStrategy = Form.useWatch('shareAddrStrategy', form) ?? 'default';

  const [clientsModalOpen, setClientsModalOpen] = useState(false);
  const [activeInbound, setActiveInbound] = useState<OpenVpnInboundRow | null>(null);
  const [clients, setClients] = useState<OpenVpnClientRow[]>([]);
  const [clientsLoading, setClientsLoading] = useState(false);
  const [newClientName, setNewClientName] = useState('');
  const [newClientRemark, setNewClientRemark] = useState('');
  const [newClientDays, setNewClientDays] = useState<number | null>(null);

  const loadList = useCallback(async () => {
    setLoading(true);
    try {
      const res = (await HttpUtil.get('/panel/api/openvpn-inbounds/list', undefined, {
        silent: true,
      })) as ApiMsg<{
        items: OpenVpnInboundRow[];
        outbounds: OpenVpnOutboundOption[];
        binaryInstalled: boolean;
      }>;
      if (res?.success && res.obj) {
        setRows(res.obj.items || []);
        setOutbounds(res.obj.outbounds || []);
        setInstalled(Boolean(res.obj.binaryInstalled));
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (open) void loadList();
  }, [open, loadList]);

  const openAdd = () => {
    setEditing(null);
    form.setFieldsValue({
      tag: '',
      remark: '',
      enabled: true,
      listen: '0.0.0.0',
      port: 1194,
      proto: 'udp',
      shareAddrStrategy: 'default',
      shareAddr: '',
      sharePort: 0,
      backupEndpoints: '',
      cfZoneId: '',
      cfRecordName: '',
      cfApiToken: '',
      subnet: '',
      dns1: '1.1.1.1',
      dns2: '8.8.8.8',
      outboundTag: 'direct',
    });
    setFormOpen(true);
  };

  const openEdit = (row: OpenVpnInboundRow) => {
    setEditing(row);
    form.setFieldsValue({
      tag: row.tag,
      remark: row.remark || '',
      enabled: row.enabled,
      listen: row.listen || '0.0.0.0',
      port: row.port,
      proto: row.proto || 'udp',
      shareAddrStrategy: row.shareAddrStrategy || 'default',
      shareAddr: row.shareAddr || '',
      sharePort: row.sharePort || 0,
      backupEndpoints: row.backupEndpoints || '',
      cfZoneId: row.cfZoneId || '',
      cfRecordName: row.cfRecordName || '',
      cfApiToken: '',
      subnet: row.subnet || '',
      dns1: row.dns1 || '1.1.1.1',
      dns2: row.dns2 || '8.8.8.8',
      outboundTag: row.outboundTag || 'direct',
    });
    setFormOpen(true);
  };

  const submitForm = async () => {
    const values = await form.validateFields();
    setSaving(true);
    try {
      const url = editing
        ? `/panel/api/openvpn-inbounds/update/${editing.id}`
        : '/panel/api/openvpn-inbounds/add';
      const res = (await HttpUtil.post(url, values, JSON_OPTS)) as ApiMsg<OpenVpnInboundRow>;
      if (res?.success) {
        messageApi.success(L('اینباند OpenVPN ذخیره شد', 'OpenVPN inbound saved'));
        setFormOpen(false);
        void loadList();
      } else {
        messageApi.error(res?.msg || L('خطا در ذخیره', 'Save failed'));
      }
    } finally {
      setSaving(false);
    }
  };

  const runAction = async (id: number, action: 'start' | 'stop' | 'del') => {
    setActionId(id);
    try {
      const res = (await HttpUtil.post(`/panel/api/openvpn-inbounds/${action}/${id}`, {}, JSON_OPTS)) as ApiMsg;
      if (res?.success) {
        messageApi.success(res.msg || L('انجام شد', 'Done'));
        void loadList();
      } else {
        messageApi.error(res?.msg || L('عملیات ناموفق بود', 'Action failed'));
      }
    } finally {
      setActionId(null);
    }
  };

  const loadClients = useCallback(async (inboundId: number) => {
    setClientsLoading(true);
    try {
      const res = (await HttpUtil.get(`/panel/api/openvpn-inbounds/${inboundId}/clients`)) as ApiMsg<
        OpenVpnClientRow[]
      >;
      if (res?.success) setClients(res.obj || []);
    } finally {
      setClientsLoading(false);
    }
  }, []);

  const openClients = (row: OpenVpnInboundRow) => {
    setActiveInbound(row);
    setClientsModalOpen(true);
    void loadClients(row.id);
  };

  const addClient = async () => {
    if (!activeInbound || !newClientName.trim()) return;
    const expiryTime =
      newClientDays && newClientDays > 0 ? Date.now() + newClientDays * 24 * 60 * 60 * 1000 : 0;
    const res = (await HttpUtil.post(`/panel/api/openvpn-inbounds/${activeInbound.id}/clients/add`, {
      name: newClientName.trim(),
      remark: newClientRemark.trim(),
      enabled: true,
      expiryTime,
    }, JSON_OPTS)) as ApiMsg<OpenVpnClientRow>;
    if (res?.success) {
      messageApi.success(L('کاربر ایجاد شد', 'Client created'));
      setNewClientName('');
      setNewClientRemark('');
      setNewClientDays(null);
      void loadClients(activeInbound.id);
      void loadList();
    } else {
      messageApi.error(res?.msg || L('خطا در ساخت کاربر', 'Failed to create client'));
    }
  };

  const toggleClient = async (cli: OpenVpnClientRow, enabled: boolean) => {
    if (!activeInbound) return;
    const res = (await HttpUtil.post(`/panel/api/openvpn-inbounds/clients/update/${cli.id}`, {
      remark: cli.remark,
      enabled,
      expiryTime: cli.expiryTime,
      totalBytes: cli.totalBytes,
    }, JSON_OPTS)) as ApiMsg;
    if (res?.success) void loadClients(activeInbound.id);
  };

  const deleteClient = async (cli: OpenVpnClientRow) => {
    if (!activeInbound) return;
    const res = (await HttpUtil.post(`/panel/api/openvpn-inbounds/clients/del/${cli.id}`, {}, JSON_OPTS)) as ApiMsg;
    if (res?.success) {
      void loadClients(activeInbound.id);
      void loadList();
    }
  };

  const fetchProfile = async (clientId: number, copyOnly: boolean) => {
    const res = (await HttpUtil.get(`/panel/api/openvpn-inbounds/clients/${clientId}/ovpn`)) as ApiMsg<{
      filename: string;
      content: string;
      shareHost: string;
      sharePort: number;
      proto: string;
    }>;
    if (!res?.success || !res.obj) {
      messageApi.error(res?.msg || L('خطا در دریافت فایل .ovpn', 'Failed to fetch .ovpn'));
      return;
    }
    if (copyOnly) {
      await navigator.clipboard.writeText(res.obj.content);
      messageApi.success(L('کانفیگ کپی شد', 'Config copied'));
      return;
    }
    const blob = new Blob([res.obj.content], { type: 'application/x-openvpn-profile' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = res.obj.filename || 'client.ovpn';
    a.click();
    URL.revokeObjectURL(url);
  };

  const outboundOptions = [
    { value: 'direct', label: L('Direct (اینترنت مستقیم سرور)', 'Direct (Server Internet)') },
    ...outbounds.map((o) => ({
      value: o.tag,
      label: `${o.tag}${o.remark ? ` — ${o.remark}` : ''} [${o.status}]`,
    })),
  ];

  return (
    <Modal
      open={open}
      onCancel={onClose}
      footer={null}
      width={1020}
      title={L('مدیریت اینباندهای OpenVPN (سرور + تانل)', 'OpenVPN Inbounds (Server & Tunnel)')}
      style={{ direction: isFa ? 'rtl' : 'ltr' }}
    >
      {messageContextHolder}
      {!installed && (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 12 }}
          message={L(
            'پکیج openvpn روی سرور نصب نیست. دستور نصب: apt-get install -y openvpn',
            'openvpn binary is not installed on this server. Run: apt-get install -y openvpn',
          )}
        />
      )}
      <Space style={{ marginBottom: 12 }}>
        <Button type="primary" icon={<PlusOutlined />} onClick={openAdd}>
          {L('افزودن اینباند OpenVPN', 'Add OpenVPN Inbound')}
        </Button>
      </Space>

      <Table
        size="small"
        rowKey="id"
        loading={loading}
        dataSource={rows}
        pagination={false}
        columns={[
          { title: 'Tag', dataIndex: 'tag' },
          {
            title: L('پروتکل / پورت', 'Proto / Port'),
            render: (_, r) => (
              <Tag color={r.proto === 'tcp' ? 'purple' : 'blue'}>
                {(r.proto || 'udp').toUpperCase()} :{r.port}
              </Tag>
            ),
          },
          {
            title: L('آدرس اشتراک (تانل)', 'Share Address'),
            render: (_, r) =>
              r.shareAddrStrategy === 'custom' && r.shareAddr ? (
                <Tag color="cyan">
                  {r.shareAddr}
                  {r.sharePort ? `:${r.sharePort}` : ''}
                </Tag>
              ) : (
                <Tag>{r.shareAddrStrategy || 'default'}</Tag>
              ),
          },
          {
            title: L('خروجی (Outbound)', 'Outbound'),
            render: (_, r) => <Tag color={r.outboundTag ? 'geekblue' : 'default'}>{r.outboundTag || 'direct'}</Tag>,
          },
          {
            title: L('وضعیت', 'Status'),
            render: (_, r) => (
              <Tag color={r.status === 'running' ? 'green' : r.status === 'error' ? 'red' : 'default'}>
                {r.status}
              </Tag>
            ),
          },
          { title: L('کاربران', 'Clients'), dataIndex: 'clientCount' },
          {
            title: L('عملیات', 'Actions'),
            render: (_, r) => (
              <Space size={4} wrap>
                {r.status === 'running' ? (
                  <Button size="small" icon={<StopOutlined />} loading={actionId === r.id} onClick={() => void runAction(r.id, 'stop')}>
                    {L('توقف', 'Stop')}
                  </Button>
                ) : (
                  <Button size="small" type="primary" icon={<PlayCircleOutlined />} loading={actionId === r.id} onClick={() => void runAction(r.id, 'start')}>
                    {L('شروع', 'Start')}
                  </Button>
                )}
                <Button size="small" icon={<TeamOutlined />} onClick={() => openClients(r)}>
                  {L('کاربران', 'Clients')}
                </Button>
                <Button size="small" icon={<EditOutlined />} onClick={() => openEdit(r)} />
                <Popconfirm title={L('حذف شود؟', 'Delete?')} onConfirm={() => void runAction(r.id, 'del')}>
                  <Button size="small" danger icon={<DeleteOutlined />} />
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />

      <Modal
        open={formOpen}
        onCancel={() => setFormOpen(false)}
        onOk={() => void submitForm()}
        confirmLoading={saving}
        title={editing ? L('ویرایش اینباند OpenVPN', 'Edit OpenVPN Inbound') : L('ساخت اینباند OpenVPN جدید', 'New OpenVPN Inbound')}
        width={620}
      >
        <Form form={form} layout="vertical" style={{ direction: isFa ? 'rtl' : 'ltr' }}>
          <Row gutter={12}>
            <Col span={12}>
              <Form.Item name="tag" label="Tag" rules={[{ required: true }]}>
                <Input placeholder="ovpn-ir-1" />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="remark" label={L('توضیحات', 'Remark')}>
                <Input placeholder={L('مثلاً تانل ایران به ترکیه', 'e.g. Iran -> Turkey')} />
              </Form.Item>
            </Col>
          </Row>
          <Row gutter={12}>
            <Col span={8}>
              <Form.Item name="proto" label={L('پروتکل', 'Protocol')}>
                <Select options={[{ value: 'udp', label: 'UDP' }, { value: 'tcp', label: 'TCP' }]} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="listen" label="Address (Listen IP)">
                <Input placeholder="0.0.0.0" />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="port" label={L('پورت', 'Port')} rules={[{ required: true }]}>
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>
          <Row gutter={12}>
            <Col span={12}>
              <Form.Item name="shareAddrStrategy" label="Share address strategy">
                <Select
                  options={[
                    { value: 'default', label: L('پیش‌فرض (آدرس سرور)', 'Default (Server Address)') },
                    { value: 'listen', label: L('آدرس Listen', 'Listen Address') },
                    { value: 'custom', label: L('Custom (آی‌پی تانل / ایران)', 'Custom (Tunnel / Iran IP)') },
                  ]}
                />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="outboundTag" label={L('اتصال به Outbound', 'Route to Outbound')}>
                <Select options={outboundOptions} />
              </Form.Item>
            </Col>
          </Row>
          {shareStrategy === 'custom' && (
            <Row gutter={12}>
              <Col span={16}>
                <Form.Item name="shareAddr" label={L('آدرس سفارشی (IP ایران / دامنه تانل)', 'Custom share address (Iran IP / domain)')} rules={[{ required: true }]}>
                  <Input placeholder="185.x.x.x or ir-tunnel.example.com" />
                </Form.Item>
              </Col>
              <Col span={8}>
                <Form.Item name="sharePort" label={L('پورت اشتراک (0 = پورت اصلی)', 'Custom share port')}>
                  <InputNumber min={0} max={65535} style={{ width: '100%' }} />
                </Form.Item>
              </Col>
            </Row>
          )}
          <Form.Item name="backupEndpoints" label={L('آدرس‌های بکاپ تانل (Multi-Remote Failover — هر خط یک ip:port)', 'Backup tunnel remotes (one ip:port per line)')}>
            <Input.TextArea rows={2} placeholder={'185.20.30.40:1194\nbackup.example.com:443'} />
          </Form.Item>
          <Row gutter={12}>
            <Col span={8}>
              <Form.Item name="cfRecordName" label={L('دامنه DNS تانل (Cloudflare)', 'CF Tunnel Domain')}>
                <Input placeholder="ovpn.example.com" />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="cfZoneId" label="CF Zone ID">
                <Input placeholder="zone id" />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="cfApiToken" label="CF API Token">
                <Input.Password placeholder={editing?.hasCfToken ? '••••••••' : 'Bearer token'} />
              </Form.Item>
            </Col>
          </Row>
          <Row gutter={12}>
            <Col span={8}>
              <Form.Item name="subnet" label={L('ساب‌نت (اختیاری)', 'Subnet (optional)')}>
                <Input placeholder="10.19.1.0/24" />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="dns1" label="DNS 1">
                <Input />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="enabled" label={L('فعال', 'Enabled')} valuePropName="checked">
                <Switch />
              </Form.Item>
            </Col>
          </Row>
        </Form>
      </Modal>

      <Modal
        open={clientsModalOpen}
        onCancel={() => setClientsModalOpen(false)}
        footer={null}
        width={760}
        title={
          activeInbound
            ? `${L('کاربران', 'Clients')}: ${activeInbound.tag} (${(activeInbound.proto || 'udp').toUpperCase()})`
            : L('کاربران', 'Clients')
        }
      >
        {activeInbound?.shareAddrStrategy === 'custom' && activeInbound.shareAddr && (
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 12 }}
            message={L(
              `تمام فایل‌های .ovpn با آدرس تانل ${activeInbound.shareAddr}:${activeInbound.sharePort || activeInbound.port} ساخته می‌شوند.`,
              `Generated .ovpn profiles will connect to ${activeInbound.shareAddr}:${activeInbound.sharePort || activeInbound.port}.`,
            )}
          />
        )}
        <Space wrap style={{ marginBottom: 12 }}>
          <Input placeholder={L('نام کاربر (انگلیسی)', 'Client name')} value={newClientName} onChange={(e) => setNewClientName(e.target.value)} style={{ width: 170 }} />
          <Input placeholder={L('توضیح', 'Remark')} value={newClientRemark} onChange={(e) => setNewClientRemark(e.target.value)} style={{ width: 170 }} />
          <InputNumber placeholder={L('روز انقضا', 'Days')} min={1} max={3650} value={newClientDays} onChange={(v) => setNewClientDays(v)} style={{ width: 110 }} />
          <Button type="primary" icon={<PlusOutlined />} onClick={() => void addClient()}>
            {L('افزودن کاربر', 'Add Client')}
          </Button>
        </Space>
        <Table
          size="small"
          rowKey="id"
          loading={clientsLoading}
          dataSource={clients}
          pagination={false}
          columns={[
            { title: L('نام', 'Name'), dataIndex: 'name' },
            { title: L('توضیح', 'Remark'), dataIndex: 'remark' },
            {
              title: L('فعال', 'Enabled'),
              render: (_, c) => <Switch size="small" checked={c.enabled} onChange={(v) => void toggleClient(c, v)} />,
            },
            {
              title: L('فایل .ovpn', '.ovpn Profile'),
              render: (_, c) => (
                <Space size={4}>
                  <Button size="small" type="primary" icon={<DownloadOutlined />} onClick={() => void fetchProfile(c.id, false)}>
                    {L('دانلود', 'Download')}
                  </Button>
                  <Button size="small" icon={<CopyOutlined />} onClick={() => void fetchProfile(c.id, true)} />
                  {c.subToken && (
                    <Button
                      size="small"
                      onClick={async () => {
                        const url = `${window.location.origin}/sub-ovpn/${c.subToken}`;
                        await navigator.clipboard.writeText(url);
                        messageApi.success(L('لینک ساب .ovpn کپی شد', 'Sub URL copied'));
                      }}
                    >
                      {L('لینک ساب', 'Sub URL')}
                    </Button>
                  )}
                  <Popconfirm title={L('حذف کاربر؟', 'Delete client?')} onConfirm={() => void deleteClient(c)}>
                    <Button size="small" danger icon={<DeleteOutlined />} />
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Modal>
    </Modal>
  );
}
