import { useEffect, useMemo, useState, type Key, type ReactNode } from 'react'
import {
  App, Button, Card, DatePicker, Dropdown, Flex, Input, InputNumber, Radio, Select, Space, Table, Tag, Tooltip, Typography,
  type TableColumnType,
} from 'antd'
import { FilterFilled, LeftOutlined, MoreOutlined, ReloadOutlined, RightOutlined, SearchOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { aapi, type Filter, type FilterOp, type Page } from './api'
import { errText, useBusy } from './ui'

// Server-side table: every sort, search, filter and page is a request to the admin API, which
// pages with keyset cursors (backend admin/listing.go). Nothing is sorted or filtered in the browser.

export type Kind = 'text' | 'num' | 'time' | 'bool' | 'enum'

export type DCol<T> = {
  key: string // server field: used for sort and filter, and as the column key
  title: ReactNode
  kind?: Kind // enables the column filter (and sorting) for this field
  options?: { value: string; label: ReactNode }[] // enum values
  sort?: boolean // default: true when kind is set
  filter?: boolean // default: true when kind is set
  nullable?: boolean // offers "is empty / is not empty"
  scale?: number // numeric filters: typed value × scale = server value (e.g. credits → mc)
  unit?: string
  render?: (row: T) => ReactNode
  align?: 'left' | 'right' | 'center'
  width?: number
  hidden?: boolean
}

export type RowAction = { key: string; label: ReactNode; icon?: ReactNode; danger?: boolean; hidden?: boolean; onClick: () => void }

const textOps: [FilterOp, string][] = [['contains', 'contains'], ['eq', 'is'], ['ne', 'is not'], ['starts', 'starts with'], ['ends', 'ends with']]
const numOps: [FilterOp, string][] = [['eq', '='], ['ne', '≠'], ['gt', '>'], ['gte', '≥'], ['lt', '<'], ['lte', '≤'], ['between', 'between']]
const timeOps: [FilterOp, string][] = [['between', 'between'], ['gte', 'on or after'], ['lte', 'on or before']]
const enumOps: [FilterOp, string][] = [['in', 'is any of'], ['nin', 'is none of']]
const nullOps: [FilterOp, string][] = [['null', 'is empty'], ['notnull', 'is not empty']]

function opsFor<T>(c: DCol<T>): [FilterOp, string][] {
  const base = c.kind === 'num' ? numOps : c.kind === 'time' ? timeOps : c.kind === 'enum' ? enumOps : c.kind === 'bool' ? [['eq', 'is'] as [FilterOp, string]] : textOps
  return c.nullable ? [...base, ...nullOps] : base
}

const opLabel = (op: FilterOp) => [...textOps, ...numOps, ...timeOps, ...enumOps, ...nullOps].find(([o]) => o === op)?.[1] ?? op

/** Turns what the panel holds into the filter the server gets (scaling numbers, ISO dates). */
function toServer<T>(c: DCol<T>, op: FilterOp, v: unknown): Filter | null {
  if (op === 'null' || op === 'notnull') return { field: c.key, op }
  const sc = (n: unknown) => (n === null || n === undefined || n === '' ? null : Number(n) * (c.scale ?? 1))
  if (c.kind === 'num') {
    if (op === 'between') {
      const [a, b] = (v as [number | null, number | null]) ?? [null, null]
      return a == null && b == null ? null : { field: c.key, op, value: [sc(a), sc(b)] }
    }
    return v == null || v === '' ? null : { field: c.key, op, value: sc(v) }
  }
  if (c.kind === 'time') {
    if (op === 'between') {
      const [a, b] = (v as [Dayjs | null, Dayjs | null] | null) ?? [null, null]
      return !a && !b ? null : { field: c.key, op, value: [a ? a.startOf('day').toISOString() : null, b ? b.endOf('day').toISOString() : null] }
    }
    const d = v as Dayjs | null
    return d ? { field: c.key, op, value: (op === 'gte' ? d.startOf('day') : d.endOf('day')).toISOString() } : null
  }
  if (c.kind === 'enum') return Array.isArray(v) && v.length ? { field: c.key, op, value: v } : null
  if (c.kind === 'bool') return v === undefined || v === null ? null : { field: c.key, op: 'eq', value: v }
  return typeof v === 'string' && v.trim() ? { field: c.key, op, value: v.trim() } : null
}

/** And back, so the panel reopens with the active filter. */
function fromServer<T>(c: DCol<T>, f?: Filter): { op: FilterOp; v: unknown } {
  const op = f?.op ?? opsFor(c)[0][0]
  if (!f) return { op, v: c.kind === 'time' && op === 'between' ? null : undefined }
  const un = (n: unknown) => (n == null ? null : Number(n) / (c.scale ?? 1))
  if (c.kind === 'num') return { op, v: op === 'between' ? (f.value as unknown[]).map(un) : un(f.value) }
  if (c.kind === 'time') return { op, v: op === 'between' ? (f.value as (string | null)[]).map((x) => (x ? dayjs(x) : null)) : dayjs(f.value as string) }
  return { op, v: f.value }
}

function describe<T>(c: DCol<T>, f: Filter): string {
  if (f.op === 'null' || f.op === 'notnull') return opLabel(f.op)
  const { v } = fromServer(c, f)
  const fmt = (x: unknown): string =>
    x == null ? '…' : dayjs.isDayjs(x) ? x.format('D MMM YYYY') : c.kind === 'enum' ? String(c.options?.find((o) => o.value === x)?.label ?? x) : String(x)
  if (f.op === 'between') return `${fmt((v as unknown[])[0])} – ${fmt((v as unknown[])[1])}`
  if (Array.isArray(v)) return `${opLabel(f.op)} ${v.map(fmt).join(', ')}`
  if (c.kind === 'bool') return v ? 'yes' : 'no'
  return `${opLabel(f.op)} ${fmt(v)}${c.unit ? ' ' + c.unit : ''}`
}

function FilterPanel<T>({ col, value, onApply, onClose }: { col: DCol<T>; value?: Filter; onApply: (f: Filter | null) => void; onClose: () => void }) {
  const init = fromServer(col, value)
  const [op, setOp] = useState<FilterOp>(init.op)
  const [v, setV] = useState<unknown>(init.v)
  const ops = opsFor(col)
  const empty = op === 'null' || op === 'notnull'
  const apply = () => {
    onApply(toServer(col, op, v))
    onClose()
  }
  let input: ReactNode = null
  if (!empty) {
    if (col.kind === 'num') {
      input = op === 'between'
        ? <Space.Compact style={{ width: '100%' }}>
            <InputNumber placeholder="min" value={(v as number[] | undefined)?.[0] ?? null} style={{ width: '50%' }}
              onChange={(x) => setV([x, (v as number[] | undefined)?.[1] ?? null])} />
            <InputNumber placeholder="max" value={(v as number[] | undefined)?.[1] ?? null} style={{ width: '50%' }}
              onChange={(x) => setV([(v as number[] | undefined)?.[0] ?? null, x])} onPressEnter={apply} />
          </Space.Compact>
        : <InputNumber autoFocus style={{ width: '100%' }} value={v as number} onChange={setV} onPressEnter={apply} suffix={col.unit} />
    } else if (col.kind === 'time') {
      input = op === 'between'
        ? <DatePicker.RangePicker allowEmpty={[true, true]} style={{ width: '100%' }} value={v as [Dayjs, Dayjs]}
            onChange={(x) => setV(x)} presets={[
              { label: 'Last 7 days', value: [dayjs().subtract(7, 'day'), dayjs()] },
              { label: 'Last 30 days', value: [dayjs().subtract(30, 'day'), dayjs()] },
              { label: 'This month', value: [dayjs().startOf('month'), dayjs()] },
            ]} />
        : <DatePicker style={{ width: '100%' }} value={v as Dayjs} onChange={setV} />
    } else if (col.kind === 'enum') {
      input = <Select mode="multiple" autoFocus allowClear style={{ width: '100%' }} placeholder="Pick values" options={col.options}
        value={(v as string[]) ?? []} onChange={setV} maxTagCount="responsive" />
    } else if (col.kind === 'bool') {
      input = <Radio.Group value={v} onChange={(e) => setV(e.target.value)} optionType="button"
        options={[{ value: true, label: 'Yes' }, { value: false, label: 'No' }]} />
    } else {
      input = <Input autoFocus allowClear value={(v as string) ?? ''} onChange={(e) => setV(e.target.value)} onPressEnter={apply} placeholder="Value" />
    }
  }
  return (
    <div style={{ padding: 12, width: 300 }} onKeyDown={(e) => e.stopPropagation()}>
      <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>Filter: {col.title}</Typography.Text>
      <Space orientation="vertical" style={{ width: '100%' }}>
        {ops.length > 1 && (
          <Select style={{ width: '100%' }} value={op} options={ops.map(([value, label]) => ({ value, label }))}
            onChange={(o) => { setOp(o); if (o === 'between' || op === 'between') setV(undefined) }} />
        )}
        {input}
        <Flex justify="space-between">
          <Button size="small" type="link" disabled={!value} onClick={() => { onApply(null); onClose() }}>Reset</Button>
          <Button size="small" type="primary" onClick={apply}>Apply</Button>
        </Flex>
      </Space>
    </div>
  )
}

export function DataTable<T extends object>({
  path, columns, rowKey = 'id', actions, toolbar, searchPlaceholder = 'Search…', search = true, defaultFilters = [], reload = 0,
  onRow, pageSize: initialSize = 20, title, size = 'middle', empty,
}: {
  path: string
  columns: DCol<T>[]
  rowKey?: string | ((r: T) => string)
  actions?: (row: T) => RowAction[]
  toolbar?: ReactNode
  searchPlaceholder?: string
  search?: boolean
  defaultFilters?: Filter[]
  reload?: number
  onRow?: (row: T) => void
  pageSize?: number
  title?: ReactNode
  size?: 'small' | 'middle'
  empty?: ReactNode
}) {
  const [sort, setSort] = useState<{ field: string; order: 'asc' | 'desc' } | null>(null)
  const [filters, setFilters] = useState<Record<string, Filter>>(() => Object.fromEntries(defaultFilters.map((f) => [f.field, f])))
  const [q, setQ] = useState('')
  const [typed, setTyped] = useState('')
  const [limit, setLimit] = useState(initialSize)
  const [cursors, setCursors] = useState<string[]>(['']) // cursor of each visited page; last = current
  const [page, setPage] = useState<Page<T> | null>(null)
  const [total, setTotal] = useState<number | undefined>()
  const [loading, setLoading] = useState(false)
  useBusy(loading)
  const { message } = App.useApp()
  const [openFilter, setOpenFilter] = useState<string | null>(null)
  const [tick, setTick] = useState(0)

  const filterList = useMemo(() => Object.values(filters), [filters])
  const cursor = cursors[cursors.length - 1]
  const query = useMemo(() => {
    const p = new URLSearchParams()
    if (sort) {
      p.set('sort', sort.field)
      p.set('order', sort.order)
    }
    if (q) p.set('q', q)
    if (filterList.length) p.set('filters', JSON.stringify(filterList))
    p.set('limit', String(limit))
    if (cursor) p.set('cursor', cursor)
    return p.toString()
  }, [sort, q, filterList, limit, cursor])

  // Any change other than paging starts again from the first page.
  const restart = () => setCursors([''])
  useEffect(restart, [path])

  useEffect(() => {
    let live = true
    setLoading(true)
    aapi<Page<T>>(path + (path.includes('?') ? '&' : '?') + query)
      .then((p) => {
        if (!live) return
        setPage(p)
        if (p.total !== undefined) setTotal(p.total)
      })
      .catch((e) => {
        if (!live) return
        const t = errText(e)
        message.error({ content: t, key: 'table:' + t, duration: 6 })
      })
      .finally(() => live && setLoading(false))
    return () => {
      live = false
    }
  }, [path, query, reload, tick, message])

  const setFilter = (key: string, f: Filter | null) => {
    setFilters((cur) => {
      const n = { ...cur }
      if (f) n[key] = f
      else delete n[key]
      return n
    })
    restart()
  }

  const visible = columns.filter((c) => !c.hidden)
  const activeSort = sort ?? (page?.sort ? { field: page.sort, order: page.order ?? 'desc' } : null)
  const antCols: TableColumnType<T>[] = visible.map((c) => {
    const sortable = c.kind && c.sort !== false
    const filterable = c.kind && c.filter !== false
    return {
      key: c.key,
      dataIndex: c.key,
      title: c.title,
      align: c.align,
      width: c.width,
      render: c.render ? (_: unknown, r: T) => c.render!(r) : undefined,
      sorter: sortable ? true : undefined,
      sortOrder: sortable && activeSort?.field === c.key ? (activeSort.order === 'asc' ? 'ascend' : 'descend') : null,
      sortDirections: ['ascend', 'descend', 'ascend'],
      showSorterTooltip: false,
      ...(filterable
        ? {
            filteredValue: filters[c.key] ? [1] : null,
            filterIcon: (on: boolean) => <FilterFilled style={{ color: on ? 'var(--ant-color-primary)' : undefined }} />,
            filterDropdownProps: { open: openFilter === c.key, onOpenChange: (o: boolean) => setOpenFilter(o ? c.key : null) },
            filterDropdown: () => (
              <FilterPanel key={c.key + JSON.stringify(filters[c.key] ?? null)} col={c} value={filters[c.key]}
                onApply={(f) => setFilter(c.key, f)} onClose={() => setOpenFilter(null)} />
            ),
          }
        : {}),
    }
  })
  if (actions) {
    antCols.push({
      key: '__actions',
      title: '',
      width: 52,
      fixed: 'right',
      align: 'center',
      render: (_: unknown, r: T) => {
        const items = actions(r).filter((a) => !a.hidden)
        if (!items.length) return null
        return (
          <Dropdown trigger={['click']} placement="bottomRight"
            menu={{ items: items.map((a) => ({ key: a.key, label: a.label, icon: a.icon, danger: a.danger, onClick: (e) => { e.domEvent.stopPropagation(); a.onClick() } })) }}>
            <Button type="text" icon={<MoreOutlined />} aria-label="Row actions" onClick={(e) => e.stopPropagation()} />
          </Dropdown>
        )
      },
    })
  }

  const items = page?.items ?? []
  const pageNo = cursors.length
  const from = items.length ? (pageNo - 1) * limit + 1 : 0
  const to = (pageNo - 1) * limit + items.length
  const colByKey = Object.fromEntries(columns.map((c) => [c.key, c]))

  return (
    <Card size="small" styles={{ body: { padding: 0 } }}>
      <Flex gap={8} wrap align="center" style={{ padding: 12 }}>
        {title && <Typography.Text strong style={{ marginRight: 8 }}>{title}</Typography.Text>}
        {search && (
          <Input.Search allowClear placeholder={searchPlaceholder} style={{ width: 300, maxWidth: '100%' }} value={typed} prefix={<SearchOutlined />}
            onChange={(e) => { setTyped(e.target.value); if (!e.target.value && q) { setQ(''); restart() } }}
            onSearch={(v) => { setQ(v.trim()); restart() }} enterButton={false} />
        )}
        <span style={{ flex: 1 }} />
        <Tooltip title="Refresh">
          <Button icon={<ReloadOutlined />} onClick={() => setTick((t) => t + 1)} disabled={loading} aria-label="Refresh" />
        </Tooltip>
        {toolbar}
      </Flex>
      {(filterList.length > 0 || q) && (
        <Flex gap={6} wrap align="center" style={{ padding: '0 12px 12px' }}>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>Filtered by</Typography.Text>
          {q && <Tag closable onClose={() => { setQ(''); setTyped(''); restart() }}>search: “{q}”</Tag>}
          {filterList.map((f) => (
            <Tag key={f.field} closable color="processing" onClose={() => setFilter(f.field, null)}
              onClick={() => setOpenFilter(f.field)} style={{ cursor: 'pointer' }}>
              {colByKey[f.field]?.title ?? f.field}: {colByKey[f.field] ? describe(colByKey[f.field], f) : f.op}
            </Tag>
          ))}
          <Button size="small" type="link" onClick={() => { setFilters({}); setQ(''); setTyped(''); restart() }}>Clear all</Button>
        </Flex>
      )}
      <Table<T>
        size={size}
        rowKey={rowKey as string}
        columns={antCols}
        dataSource={items}
        pagination={false}
        scroll={{ x: 'max-content' }}
        locale={{ emptyText: loading ? ' ' : empty ?? (filterList.length || q ? 'No rows match these filters.' : 'Nothing here yet.') }}
        onChange={(_, __, sorter) => {
          const s = Array.isArray(sorter) ? sorter[0] : sorter
          setSort(s?.order ? { field: String(s.columnKey as Key), order: s.order === 'ascend' ? 'asc' : 'desc' } : null)
          restart()
        }}
        onRow={onRow ? (r) => ({ onClick: () => onRow(r), style: { cursor: 'pointer' } }) : undefined}
      />
      <Flex gap={12} wrap align="center" justify="flex-end" style={{ padding: 12 }}>
        <Typography.Text type="secondary" style={{ fontSize: 13 }}>
          {items.length ? `${from.toLocaleString('en-IN')}–${to.toLocaleString('en-IN')}` : '0'}
          {total !== undefined && ` of ${total.toLocaleString('en-IN')}`}
        </Typography.Text>
        <Select size="small" value={limit} style={{ width: 110 }} onChange={(n) => { setLimit(n); restart() }}
          options={[10, 20, 50, 100].map((n) => ({ value: n, label: `${n} / page` }))} />
        <Space.Compact>
          <Button size="small" icon={<LeftOutlined />} disabled={pageNo === 1 || loading} onClick={() => setCursors((c) => c.slice(0, -1))}>Prev</Button>
          <Button size="small" disabled>{pageNo}</Button>
          <Button size="small" disabled={!page?.next_cursor || loading} onClick={() => setCursors((c) => [...c, page!.next_cursor!])}>
            Next <RightOutlined />
          </Button>
        </Space.Compact>
      </Flex>
    </Card>
  )
}
