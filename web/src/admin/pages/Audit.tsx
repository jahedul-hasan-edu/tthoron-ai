import { useState } from 'react'
import { DatePicker, Flex, Switch, Typography } from 'antd'
import { EyeOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { qs, when } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { Json, Mono, PageHead, Status, ViewModal, useAdmin } from '../ui'

type Row = { id: string; created_at: string; actor_type: string; actor_email: string; action: string; target_type: string; target_id: string; ip: string; meta: unknown }

export default function Audit() {
  const { me } = useAdmin()
  const [range, setRange] = useState<[Dayjs, Dayjs]>([dayjs().subtract(7, 'day'), dayjs()])
  const [reads, setReads] = useState(false)
  const [open, setOpen] = useState<Row | null>(null)
  const supportOnly = me.roles.every((r) => r === 'support')
  // The window is required and at most 31 days (the log is partitioned by month).
  const path = '/audit' + qs({
    from: range[0].startOf('day').toISOString().replace(/\.\d+Z$/, 'Z'),
    to: range[1].add(1, 'day').startOf('day').toISOString().replace(/\.\d+Z$/, 'Z'),
    include_reads: reads ? 1 : undefined,
  })
  const cols: DCol<Row>[] = [
    { key: 'created_at', title: 'When', kind: 'time', render: (r) => when(r.created_at) },
    { key: 'actor_email', title: 'Actor', kind: 'text', render: (r) => r.actor_email || r.actor_type },
    { key: 'action', title: 'Action', kind: 'text', render: (r) => <Status s={r.action} /> },
    { key: 'target_type', title: 'Target type', kind: 'text' },
    { key: 'target_id', title: 'Target', kind: 'text', render: (r) => <Mono muted>{r.target_id.slice(0, 24)}</Mono> },
    { key: 'ip', title: 'IP', kind: 'text', render: (r) => <Mono muted>{r.ip || '—'}</Mono> },
  ]
  return (
    <>
      <PageHead title="Audit log"
        sub={`Append-only record of every admin action${supportOnly ? '. You see your own actions' : ''}. Entries can't be edited or deleted. Windows are limited to 31 days.`}
        extra={<Flex gap={12} align="center" wrap>
          <DatePicker.RangePicker value={range} allowClear={false} maxDate={dayjs()}
            disabledDate={(d, info) => !!info.from && Math.abs(d.diff(info.from, 'day')) > 30}
            onChange={(v) => v?.[0] && v[1] && setRange([v[0], v[1]])} />
          <Flex gap={6} align="center"><Switch size="small" checked={reads} onChange={setReads} /><Typography.Text>Include page views</Typography.Text></Flex>
        </Flex>} />
      <DataTable<Row> path={path} columns={cols} searchPlaceholder="Actor, action, target or IP" onRow={setOpen}
        actions={(r) => [{ key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setOpen(r) }]} />
      {open && (
        <ViewModal title={open.action} onClose={() => setOpen(null)} width={720} items={[
          { label: 'When', value: when(open.created_at) },
          { label: 'Actor', value: open.actor_email || open.actor_type },
          { label: 'Target', value: <Mono>{open.target_type} {open.target_id}</Mono> },
          { label: 'IP', value: <Mono>{open.ip || '—'}</Mono> },
          { label: 'Details', value: <Json v={open.meta} /> },
        ]} />
      )}
    </>
  )
}
