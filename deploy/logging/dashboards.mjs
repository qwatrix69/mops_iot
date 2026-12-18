// Runs in the pinned Kibana container after the mops-logs data view is ready.
const view = 'mops-logs';
const query = (text) => ({ language: 'kuery', query: text });
const count = {
  label: 'События', dataType: 'number', operationType: 'count',
  isBucketed: false, scale: 'ratio', sourceField: '___records___',
};
const time = {
  label: 'Время', dataType: 'date', operationType: 'date_histogram',
  isBucketed: true, scale: 'interval', sourceField: '@timestamp',
  params: { interval: 'auto', includeEmptyRows: true, dropPartials: false },
};
function top(field, size = 10) {
  return {
    label: field, dataType: 'string', operationType: 'terms', sourceField: field,
    isBucketed: true, scale: 'ordinal',
    params: { size, orderBy: { type: 'column', columnId: 'n' }, orderDirection: 'desc', otherBucket: false, missingBucket: false },
  };
}

async function save(type, id, attributes, references = []) {
  const res = await fetch('http://kibana:5601/api/saved_objects/' + type + '/' + id + '?overwrite=true', {
    method: 'POST',
    headers: { 'kbn-xsrf': 'mops', 'Content-Type': 'application/json' },
    body: JSON.stringify({ attributes, references }),
    signal: AbortSignal.timeout(30000),
  });
  const result = await res.json();
  if (!res.ok || result.id !== id) throw new Error(id + ': ' + JSON.stringify(result));
}

async function chart(id, title, filter, field, timeline) {
  const columns = timeline ? { x: time, series: top(field), n: count } : { x: top(field), n: count };
  const layer = {
    layerId: 'logs', layerType: 'data', accessors: ['n'], xAccessor: 'x',
    seriesType: timeline ? 'bar_stacked' : 'bar_horizontal',
    ...(timeline && { splitAccessor: 'series' }),
  };
  await save('lens', id, {
    title, visualizationType: 'lnsXY',
    state: {
      query: query(filter), filters: [],
      datasourceStates: { formBased: { layers: {
        logs: { columns, columnOrder: Object.keys(columns), incompleteColumns: {} },
      } } },
      visualization: {
        legend: { isVisible: timeline, position: 'bottom' },
        valueLabels: timeline ? 'hide' : 'show',
        preferredSeriesType: layer.seriesType, layers: [layer],
      },
    },
  }, [{ type: 'index-pattern', id: view, name: 'indexpattern-datasource-layer-logs' }]);
}

async function dashboard({ id, title, description, filter, charts, columns }) {
  const references = [];
  const panels = [];
  function panel(type, objectId, x, y, w, h) {
    const i = String(panels.length + 1);
    const name = 'panel_' + i;
    references.push({ type, id: objectId, name });
    panels.push({ type, panelIndex: i, panelRefName: name, gridData: { x, y, w, h, i }, embeddableConfig: {} });
  }
  for (const [key, caption, field, extra] of charts) {
    const chartId = id + '-' + key;
    const timeline = panels.length === 0;
    await chart(chartId, caption, extra || '', field, timeline);
    if (timeline) panel('lens', chartId, 0, 0, 48, 12);
    else panel('lens', chartId, (panels.length - 1) * 24, 12, 24, 12);
  }
  const search = id + '-events';
  await save('search', search, {
    title: 'События · ' + title, columns, sort: [['@timestamp', 'desc']],
    kibanaSavedObjectMeta: { searchSourceJSON: JSON.stringify({
      indexRefName: 'kibanaSavedObjectMeta.searchSourceJSON.index',
      query: query(''), filter: [],
    }) },
  }, [{ type: 'index-pattern', id: view, name: 'kibanaSavedObjectMeta.searchSourceJSON.index' }]);
  panel('search', search, 0, 24, 48, 16);
  await save('dashboard', id, {
    title: 'МОПС · ' + title, description, timeRestore: false,
    panelsJSON: JSON.stringify(panels),
    optionsJSON: JSON.stringify({ useMargins: true, syncColors: true, hidePanelTitles: false }),
    kibanaSavedObjectMeta: { searchSourceJSON: JSON.stringify({ query: query(filter), filter: [] }) },
  }, references);
  console.log('Provisioned', id);
}

const trace = ['service', 'action', 'packetId', 'deviceId'];
await dashboard({
  id: 'mops-flow', title: 'Путь пакета',
  description: 'События трёх сервисов. Добавьте фильтр packetId для разбора одной доставки.',
  filter: 'service : ("data-simulator" or "iot-controller" or "rule-engine")',
  charts: [
    ['timeline', 'События по сервисам', 'service'],
    ['actions', 'Этапы доставки', 'action', 'action : ("telemetry.sent" or "telemetry.accepted" or "outbox.published" or "delivery.processed")'],
    ['devices', 'Устройства по числу принятых пакетов', 'deviceId', 'action : "telemetry.accepted"'],
  ],
  columns: [...trace, 'sequence', 'message'],
});
await dashboard({
  id: 'mops-errors', title: 'Ошибки и повторы',
  description: 'Предупреждения, ошибки и повторные поступления пакетов.',
  filter: 'level : (WARN or ERROR) or action : "telemetry.duplicate"',
  charts: [
    ['timeline', 'Проблемные события по сервисам', 'service'],
    ['actions', 'Операции с ошибками и повторы', 'action'],
    ['devices', 'Затронутые устройства', 'deviceId'],
  ],
  columns: ['level', ...trace, 'status', 'message', 'error'],
});
await dashboard({
  id: 'mops-rules', title: 'Срабатывания правил',
  description: 'Сохранённые оповещения Rule Engine. Один пакет может вызвать несколько оповещений.',
  filter: 'service : "rule-engine" and action : "rule.triggered"',
  charts: [
    ['timeline', 'Оповещения по типу правила', 'kind'],
    ['ids', 'Срабатывания по правилам', 'ruleId'],
    ['devices', 'Устройства по числу оповещений', 'deviceId'],
  ],
  columns: ['ruleId', 'kind', 'deviceId', 'sequence', 'packetId', 'message'],
});
