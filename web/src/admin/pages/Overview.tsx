import { Link } from 'react-router-dom'
import { Badge, Button, Card, Col, Row, Skeleton, Table, Typography } from 'antd'
import { credits, taka } from '../../api'
import { qs, when } from '../api'
import { LoadFailed, Mono, PageHead, Stat, Status, useAdmin, useLoad } from '../ui'

type O = {
  users: number; new_users_7d: number; active_users_7d: number
  revenue_30d_poisha: number; fees_30d_poisha: number; payments_30d: number
  credits_issued_30d_mc: number; credits_consumed_30d_mc: number
  generations_24h: number; failed_24h: number; pending_approvals: number; failed_approvals: number
  plans: { plan_id: string; count: number }[]
  trend: { day: string; generations: number; credits_mc: number }[]
}
type AuditRow = { id: string; created_at: string; actor_email: string; action: string; target_type: string; target_id: string }

export default function Overview() {
  const { can } = useAdmin()
  const { data: o, error, reload } = useLoad<O>('/overview')
  const now = new Date()
  const from = new Date(now.getTime() - 7 * 86400e3).toISOString().replace(/\.\d+Z$/, 'Z')
  const to = new Date(now.getTime() + 60e3).toISOString().replace(/\.\d+Z$/, 'Z')
  const audit = useLoad<{ items: AuditRow[] }>(can('audit:read') ? '/audit' + qs({ from, to, limit: 8 }) : null)
  if (error && !o) return <LoadFailed error={error} retry={reload} />
  if (!o) return <Skeleton active />
  const peak = Math.max(1, ...o.trend.map((d) => d.generations))
  const errRate = o.generations_24h ? (o.failed_24h / o.generations_24h) * 100 : 0
  return (
    <>
      <PageHead title="Overview" sub={`Last 30 days unless noted. Updated ${when(new Date().toISOString())}.`}
        extra={(o.pending_approvals > 0 || o.failed_approvals > 0) && (
          <Link to="/admin/approvals">
            <Badge count={o.pending_approvals + o.failed_approvals} size="small">
              <Button>{o.pending_approvals} waiting for approval{o.failed_approvals > 0 && ` · ${o.failed_approvals} failed`}</Button>
            </Badge>
          </Link>
        )} />
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={12} lg={6}><Stat label="Users" value={o.users.toLocaleString('en-IN')} hint={`+${o.new_users_7d} this week · ${o.active_users_7d} active`} /></Col>
        <Col xs={12} lg={6}><Stat label="Revenue" value={taka(o.revenue_30d_poisha)} hint={`${o.payments_30d} payments · fees ${taka(o.fees_30d_poisha)}`} /></Col>
        <Col xs={12} lg={6}><Stat label="Credits issued" value={credits(o.credits_issued_30d_mc)} hint={`${credits(o.credits_consumed_30d_mc)} consumed`} /></Col>
        <Col xs={12} lg={6}><Stat label="Generations, 24 h" value={o.generations_24h.toLocaleString('en-IN')} hint={`${errRate.toFixed(1)}% failed`} tone={errRate > 5 ? 'warn' : undefined} /></Col>
      </Row>
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} lg={14}>
          <Card size="small" title="Generations, 14 days">
            <div className="bars" aria-label="Generations per day">
              {o.trend.map((d) => (
                <div key={d.day} title={`${d.day}: ${d.generations} generations, ${credits(d.credits_mc)} credits`}>
                  <i style={{ height: `${(d.generations / peak) * 110}px` }} />
                  <span>{d.day.slice(8)}</span>
                </div>
              ))}
            </div>
          </Card>
        </Col>
        <Col xs={24} lg={10}>
          <Card size="small" title="Plans">
            <Table size="small" rowKey="plan_id" pagination={false} dataSource={o.plans} showHeader={false} columns={[
              { dataIndex: 'plan_id', render: (p: string) => <span style={{ textTransform: 'capitalize' }}>{p}</span> },
              { dataIndex: 'count', align: 'right', render: (n: number) => <b>{n.toLocaleString('en-IN')}</b> },
            ]} />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>Bronze counts workspaces without a paid subscription.</Typography.Text>
          </Card>
        </Col>
      </Row>
      {audit.data && (
        <Card size="small" title="Recent admin activity" extra={<Link to="/admin/audit">Audit log →</Link>}>
          <Table size="small" rowKey="id" pagination={false} dataSource={audit.data.items} locale={{ emptyText: 'No admin activity this week.' }} columns={[
            { title: 'When', render: (_, a: AuditRow) => when(a.created_at) },
            { title: 'Action', render: (_, a: AuditRow) => <Status s={a.action} /> },
            { title: 'Actor', render: (_, a: AuditRow) => a.actor_email || 'system' },
            { title: 'Target', render: (_, a: AuditRow) => <Mono muted>{a.target_type} {a.target_id.slice(0, 12)}</Mono> },
          ]} />
        </Card>
      )}
    </>
  )
}
