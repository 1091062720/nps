(function ($) {
    'use strict';

    var boot = window.NPS_DASHBOARD_BOOT || {};
    var baseUrl = String(boot.baseUrl || '').replace(/\/+$/, '');
    var COLORS = {
        blue: '#4f6ef7', indigo: '#6366f1', cyan: '#06b6d4', green: '#10b981',
        amber: '#f59e0b', rose: '#f43f5e', violet: '#8b5cf6', slate: '#64748b'
    };
    var charts = {};
    var metricState = { range: 'today', seq: 0, loaded: false, data: null };
    var RANGE_NAMES = { today: '今日', week: '本周', month: '本月' };

    function pad2(n) { return n < 10 ? '0' + n : String(n); }
    function fmtNumber(v, digits) {
        var n = Number(v);
        if (!isFinite(n)) return '--';
        return n.toFixed(digits == null ? 1 : digits);
    }
    function fmtBytes(n) {
        n = Number(n) || 0;
        if (typeof window.changeunit === 'function') return window.changeunit(n);
        if (Math.abs(n) < 1024) return n.toFixed(0) + 'B';
        var units = ['KB', 'MB', 'GB', 'TB'];
        var i = -1;
        do { n /= 1024; i++; } while (Math.abs(n) >= 1024 && i < units.length - 1);
        return n.toFixed(2) + units[i];
    }
    function fmtRate(n) { return fmtBytes(n) + '/s'; }
    function fmtTime(ts) {
        var d = new Date(ts * 1000);
        return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()) + ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    }
    function fmtClock(d) {
        d = d || new Date();
        return pad2(d.getHours()) + ':' + pad2(d.getMinutes()) + ':' + pad2(d.getSeconds());
    }
    function fmtBucket(seconds) {
        seconds = Number(seconds) || 0;
        if (seconds < 60) return seconds + ' 秒';
        if (seconds < 3600) return Math.round(seconds / 60) + ' 分钟';
        if (seconds < 86400) return Math.round(seconds / 3600) + ' 小时';
        return Math.round(seconds / 86400) + ' 天';
    }
    function escapeHtml(s) {
        return $('<div/>').text(s == null ? '' : String(s)).html();
    }
    function alpha(hex, a) {
        var h = hex.replace('#', '');
        if (h.length === 3) h = h[0] + h[0] + h[1] + h[1] + h[2] + h[2];
        var n = parseInt(h, 16);
        return 'rgba(' + ((n >> 16) & 255) + ',' + ((n >> 8) & 255) + ',' + (n & 255) + ',' + a + ')';
    }
    function gradientArea(color) {
        if (!window.echarts || !echarts.graphic || !echarts.graphic.LinearGradient) return alpha(color, 0.12);
        return new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: alpha(color, 0.22) },
            { offset: 1, color: alpha(color, 0.01) }
        ]);
    }

    function lineOption(cfg) {
        var labels = cfg.labels || [];
        var compact = labels.length <= 24;
        var series = (cfg.series || []).map(function (s) {
            return {
                name: s.name,
                type: 'line',
                smooth: 0.35,
                smoothMonotone: 'x',
                showSymbol: compact,
                symbol: 'circle',
                symbolSize: 6,
                lineStyle: { width: 2.4, color: s.color },
                itemStyle: { color: s.color, borderColor: '#fff', borderWidth: 1.5 },
                areaStyle: s.area ? { color: gradientArea(s.color) } : undefined,
                emphasis: { focus: 'series', scale: 1.2 },
                data: s.data
            };
        });
        return {
            animationDuration: 450,
            animationEasing: 'cubicOut',
            color: series.map(function (s) { return s.lineStyle.color; }),
            legend: {
                show: true, top: 0, right: 2, icon: 'roundRect',
                itemWidth: 12, itemHeight: 4, itemGap: 16,
                textStyle: { color: '#64748b', fontSize: 11, fontWeight: 500 }
            },
            tooltip: {
                trigger: 'axis',
                confine: true,
                backgroundColor: 'rgba(15,23,42,0.94)',
                borderWidth: 0,
                padding: [10, 12],
                textStyle: { color: '#fff', fontSize: 12 },
                extraCssText: 'border-radius:10px;box-shadow:0 12px 30px rgba(15,23,42,.22);',
                axisPointer: { type: 'line', lineStyle: { color: '#cbd5e1', type: 'dashed' } },
                formatter: function (params) {
                    if (!params || !params.length) return '';
                    var html = '<div class="nps-tip-title">' + escapeHtml(params[0].axisValue) + '</div>';
                    $.each(params, function (_, p) {
                        var val = p.data && p.data.value != null ? p.data.value : p.data;
                        html += '<div class="nps-tip-row"><span class="nps-tip-dot" style="background:' + p.color + '"></span><span class="nps-tip-name">' +
                            escapeHtml(p.seriesName) + '</span><strong class="nps-tip-val">' + cfg.formatValue(val) + '</strong></div>';
                    });
                    return html;
                }
            },
            grid: { left: 12, right: 18, top: 36, bottom: 6, containLabel: true },
            xAxis: {
                type: 'category', boundaryGap: false, data: labels,
                axisLine: { lineStyle: { color: '#e2e8f0' } },
                axisTick: { show: false },
                axisLabel: { color: '#94a3b8', fontSize: 11, margin: 12, hideOverlap: true }
            },
            yAxis: {
                type: 'value', min: cfg.min, max: cfg.max,
                splitNumber: cfg.splitNumber || 4,
                axisLine: { show: false }, axisTick: { show: false },
                splitLine: { lineStyle: { color: '#edf1f7', type: 'dashed' } },
                axisLabel: { color: '#94a3b8', fontSize: 11, formatter: cfg.formatAxis || function (v) { return v; } }
            },
            series: series
        };
    }

    function values(points, field, mapFn) {
        return points.map(function (p) {
            var v = Number(p[field]);
            if (!isFinite(v)) v = 0;
            return mapFn ? mapFn(v) : Math.round(v * 1000) / 1000;
        });
    }

    function setChartOption(key, option) {
        if (!charts[key]) return;
        charts[key].hideLoading();
        charts[key].setOption(option, true);
    }

    function renderMetricCharts(res) {
        var points = res.points || [];
        var grid = document.getElementById('metricCharts');
        var empty = document.getElementById('metricsEmpty');
        if (!points.length) {
            $.each(charts, function (_, c) { c.hideLoading(); });
            if (grid) $('#metricCharts').hide();
            if (empty) $(empty).show();
            return;
        }
        if (empty) $(empty).hide();
        if (grid) $('#metricCharts').show();
        var labels = points.map(function (p) { return p.label; });

        setChartOption('load', lineOption({
            labels: labels,
            series: [
                { name: '1 分钟', color: COLORS.blue, area: true, data: values(points, 'l1') },
                { name: '5 分钟', color: COLORS.cyan, data: values(points, 'l5') },
                { name: '15 分钟', color: COLORS.violet, data: values(points, 'l15') }
            ],
            formatValue: function (v) { return fmtNumber(v, 2); }
        }));

        setChartOption('cpu', lineOption({
            labels: labels, min: 0, max: 100,
            series: [{ name: 'CPU 使用率', color: COLORS.blue, area: true, data: values(points, 'cpu', function (v) { return Math.round(v * 10) / 10; }) }],
            formatValue: function (v) { return fmtNumber(v, 1) + '%'; },
            formatAxis: function (v) { return v + '%'; }
        }));

        setChartOption('memory', lineOption({
            labels: labels, min: 0, max: 100,
            series: [
                { name: '内存使用率', color: COLORS.cyan, area: true, data: values(points, 'mem', function (v) { return Math.round(v * 10) / 10; }) },
                { name: 'Swap 使用率', color: COLORS.rose, data: values(points, 'swap', function (v) { return Math.round(v * 10) / 10; }) }
            ],
            formatValue: function (v) { return fmtNumber(v, 1) + '%'; },
            formatAxis: function (v) { return v + '%'; }
        }));

        setChartOption('connections', lineOption({
            labels: labels,
            series: [
                { name: 'TCP', color: COLORS.green, area: true, data: values(points, 'tcp', function (v) { return Math.round(v); }) },
                { name: 'UDP', color: COLORS.violet, data: values(points, 'udp', function (v) { return Math.round(v); }) }
            ],
            formatValue: function (v) { return fmtNumber(v, 0); },
            formatAxis: function (v) { return Math.round(v); }
        }));

        setChartOption('bandwidth', lineOption({
            labels: labels,
            series: [
                { name: '入站', color: COLORS.green, area: true, data: values(points, 'io_recv') },
                { name: '出站', color: COLORS.amber, data: values(points, 'io_send') }
            ],
            formatValue: function (v) { return fmtRate(v); },
            formatAxis: function (v) { return fmtBytes(v); }
        }));
    }

    function clearSummary() {
        ['sumCpuAvg', 'sumCpuMax', 'sumMemAvg', 'sumMemMax', 'sumLoadAvg', 'sumLoadMax', 'sumConnAvg', 'sumConnMax',
            'sumPeakIn', 'sumPeakOut', 'sumTrafficIn', 'sumTrafficOut'].forEach(function (id) {
            var el = document.getElementById(id);
            if (el) el.textContent = id.indexOf('Max') > 0 || id === 'sumPeakOut' || id === 'sumTrafficOut' ? '--' : '--';
        });
    }

    function renderSummary(res) {
        var sum = res.summary || {};
        if (!sum.samples) { clearSummary(); return; }
        $('#sumCpuAvg').text(fmtNumber(sum.cpu_avg, 1) + '%');
        $('#sumCpuMax').text('峰值 ' + fmtNumber(sum.cpu_max, 1) + '%');
        $('#sumMemAvg').text(fmtNumber(sum.mem_avg, 1) + '%');
        $('#sumMemMax').text('峰值 ' + fmtNumber(sum.mem_max, 1) + '%');
        $('#sumLoadAvg').text(fmtNumber(sum.load1_avg, 2));
        $('#sumLoadMax').text('峰值 ' + fmtNumber(sum.load1_max, 2));
        $('#sumConnAvg').text(fmtNumber(sum.tcp_avg, 1));
        $('#sumConnMax').text('峰值 ' + fmtNumber(sum.tcp_max, 0));
        $('#sumPeakIn').text(fmtRate(sum.io_recv_max));
        $('#sumPeakOut').text('出站 ' + fmtRate(sum.io_send_max));
        $('#sumTrafficIn').text(fmtBytes(sum.traffic_in));
        $('#sumTrafficOut').text('出站 ' + fmtBytes(sum.traffic_out));
    }

    function updateLive(cur) {
        if (!cur) return;
        var cpu = Math.max(0, Math.min(100, Number(cur.cpu) || 0));
        var mem = Math.max(0, Math.min(100, Number(cur.mem != null ? cur.mem : cur.virtual_mem) || 0));
        $('#overview_cpu').text(fmtNumber(cpu, 1) + '%');
        $('#overview_cpu_bar').css('width', cpu + '%');
        $('#overview_memory').text(fmtNumber(mem, 1) + '%');
        $('#overview_memory_bar').css('width', mem + '%');
        var l1 = cur.l1 != null ? cur.l1 : cur.load1;
        var l5 = cur.l5 != null ? cur.l5 : cur.load5;
        var l15 = cur.l15 != null ? cur.l15 : cur.load15;
        var loads = (l1 != null ? l1 : 0) + ' / ' + (l5 != null ? l5 : 0) + ' / ' + (l15 != null ? l15 : 0);
        $('#overview_load').text(loads);
        $('#overview_tcp').text(Math.round(Number(cur.tcp) || 0));
        $('#overview_udp').text(Math.round(Number(cur.udp) || 0));
        $('#overview_send').text(fmtRate(cur.io_send));
        $('#overview_recv').text(fmtRate(cur.io_recv));
    }

    function renderMetrics(res) {
        metricState.loaded = true;
        metricState.data = res;
        renderSummary(res);
        renderMetricCharts(res);
        updateLive(res.current);
        var start = fmtTime(res.start_at);
        var end = fmtTime(res.end_at);
        var caption = '统计范围：' + (RANGE_NAMES[res.range] || res.range) + ' · ' + start + ' ~ ' + end;
        if (res.summary && res.summary.samples) {
            caption += ' · ' + res.summary.samples + ' 个原始采样 · 图表每 ' + fmtBucket(res.bucket_seconds) + '聚合';
        }
        if (res.data_since && res.data_since > res.start_at + 120) {
            caption += ' · 历史数据自 ' + fmtTime(res.data_since) + ' 开始累计';
        }
        $('#metricsCaption').text(caption);
        $('#metricsUpdated').text('更新于 ' + fmtClock(new Date()));
    }

    function showMetricsError(msg) {
        $.each(charts, function (key, c) {
            if (key === 'flow' || key === 'counts') return;
            c.hideLoading();
        });
        $('#metricsCaption').text(msg || '监控数据加载失败');
        $('#metricsUpdated').text('刷新于 ' + fmtClock(new Date()));
    }

    function setActiveRange(range) {
        $('.nps-range-btn').removeClass('is-active').filter('[data-range="' + range + '"]').addClass('is-active');
    }

    function loadMetrics(range, fromUser) {
        if (!boot.systemInfoDisplay || !document.getElementById('load')) return;
        if (!RANGE_NAMES[range]) range = 'today';
        metricState.range = range;
        setActiveRange(range);
        var seq = ++metricState.seq;
        var $btn = $('#metricsRefreshBtn');
        if (fromUser) $btn.addClass('is-spinning');
        if (!metricState.loaded) {
            $.each(['load', 'cpu', 'memory', 'connections', 'bandwidth'], function (_, key) {
                if (charts[key]) charts[key].showLoading('default', {
                    text: '加载中...', color: COLORS.blue, textColor: '#64748b',
                    maskColor: 'rgba(255,255,255,0.72)', fontSize: 12
                });
            });
        }
        $.ajax({
            url: baseUrl + '/index/metrics',
            type: 'GET',
            data: { range: range, _t: Date.now() },
            dataType: 'json',
            cache: false,
            timeout: 20000
        }).done(function (res) {
            if (seq !== metricState.seq) return;
            if (!res || res.status !== 1) {
                showMetricsError((res && res.msg) || '监控数据加载失败');
                return;
            }
            renderMetrics(res);
        }).fail(function () {
            if (seq === metricState.seq) showMetricsError('监控数据请求失败，请稍后重试');
        }).always(function () {
            if (seq === metricState.seq) $btn.removeClass('is-spinning');
        });
    }

    function initCharts() {
        if (!window.echarts) return;
        ['flow', 'counts'].forEach(function (key) {
            var el = document.getElementById(key);
            if (el) charts[key] = echarts.init(el);
        });
        ['load', 'cpu', 'memory', 'connections', 'bandwidth'].forEach(function (key) {
            var el = document.getElementById(key);
            if (el) charts[key] = echarts.init(el);
        });
        renderFlowPie();
        renderCountsPie();
    }

    function renderFlowPie() {
        var chart = charts.flow;
        if (!chart) return;
        var inlet = Number(boot.flow && boot.flow.inlet) || 0;
        var exportVal = Number(boot.flow && boot.flow.export) || 0;
        var total = inlet + exportVal;
        var graphic = total > 0 ? [
            { type: 'text', left: 'center', top: '35%', silent: true, style: { text: fmtBytes(total), fill: '#0f172a', fontSize: 18, fontWeight: 700, fontFamily: 'inherit', textAlign: 'center' } },
            { type: 'text', left: 'center', top: '44%', silent: true, style: { text: '累计流量', fill: '#94a3b8', fontSize: 11, fontFamily: 'inherit', textAlign: 'center' } }
        ] : [
            { type: 'text', left: 'center', top: '38%', silent: true, style: { text: '暂无流量数据', fill: '#94a3b8', fontSize: 13, fontFamily: 'inherit', textAlign: 'center' } }
        ];
        chart.setOption({
            color: [COLORS.blue, COLORS.cyan],
            tooltip: {
                trigger: 'item', confine: true, backgroundColor: 'rgba(15,23,42,0.94)', borderWidth: 0,
                padding: [10, 12], textStyle: { color: '#fff', fontSize: 12 },
                formatter: function (p) { return escapeHtml(p.name) + '<br/><strong>' + fmtBytes(p.value) + '</strong> · ' + p.percent + '%'; }
            },
            legend: {
                bottom: 2, left: 'center', icon: 'circle', itemWidth: 9, itemHeight: 9, itemGap: 24,
                textStyle: { color: '#64748b', fontSize: 12 }
            },
            graphic: graphic,
            series: [{
                name: '流量分布', type: 'pie', radius: ['52%', '74%'], center: ['50%', '43%'],
                avoidLabelOverlap: false, label: { show: false }, labelLine: { show: false },
                itemStyle: { borderRadius: 7, borderColor: '#fff', borderWidth: 3 },
                emphasis: { scale: true, scaleSize: 5 },
                data: [
                    { name: '入站流量', value: inlet },
                    { name: '出站流量', value: exportVal }
                ]
            }]
        }, true);
    }

    function renderCountsPie() {
        var chart = charts.counts;
        if (!chart) return;
        var palette = [COLORS.blue, COLORS.violet, COLORS.cyan, COLORS.green, COLORS.amber, COLORS.rose, COLORS.slate];
        var data = (boot.counts || []).map(function (item) { return { name: item.name, value: Number(item.value) || 0 }; });
        var total = data.reduce(function (sum, item) { return sum + item.value; }, 0);
        var graphic = total > 0 ? [
            { type: 'text', left: 'center', top: '35%', silent: true, style: { text: String(total), fill: '#0f172a', fontSize: 20, fontWeight: 700, fontFamily: 'inherit', textAlign: 'center' } },
            { type: 'text', left: 'center', top: '45%', silent: true, style: { text: '规则总数', fill: '#94a3b8', fontSize: 11, fontFamily: 'inherit', textAlign: 'center' } }
        ] : [
            { type: 'text', left: 'center', top: '38%', silent: true, style: { text: '暂无隧道配置', fill: '#94a3b8', fontSize: 13, fontFamily: 'inherit', textAlign: 'center' } }
        ];
        chart.setOption({
            color: palette,
            tooltip: {
                trigger: 'item', confine: true, backgroundColor: 'rgba(15,23,42,0.94)', borderWidth: 0,
                padding: [10, 12], textStyle: { color: '#fff', fontSize: 12 },
                formatter: function (p) { return escapeHtml(p.name) + '<br/><strong>' + p.value + '</strong> 条 · ' + p.percent + '%'; }
            },
            legend: {
                bottom: 2, left: 'center', icon: 'circle', itemWidth: 8, itemHeight: 8, itemGap: 12,
                type: 'scroll', width: '92%', textStyle: { color: '#64748b', fontSize: 11 }
            },
            graphic: graphic,
            series: [{
                name: '类型分布', type: 'pie', radius: ['46%', '70%'], center: ['50%', '43%'],
                avoidLabelOverlap: false, label: { show: false }, labelLine: { show: false },
                itemStyle: { borderRadius: 6, borderColor: '#fff', borderWidth: 2 },
                emphasis: { scale: true, scaleSize: 5 },
                data: data
            }]
        }, true);
    }

    // ---------------- NPC update center ----------------
    var npcUpdateLatest = '';
    function npcStageLabel(stage) {
        var labels = {
            sending: '下发中', sent: '已下发', accepted: '已接收', downloading: '下载中',
            installing: '安装中', success: '更新成功', skipped: '已是最新', error: '失败',
            running: '执行中', partial: '部分成功', failed: '失败'
        };
        return labels[stage] || stage || '';
    }
    function badgeClass(stage) {
        if (stage === 'success' || stage === 'skipped') return 'nps-badge-green';
        if (stage === 'error' || stage === 'failed') return 'nps-badge-rose';
        if (stage === 'partial') return 'nps-badge-amber';
        return 'nps-badge-blue';
    }
    function updateNpcPanel(res) {
        if (!res || res.status != 1) return;
        var $summary = $('#npc_update_summary');
        if (!$summary.length) return;
        npcUpdateLatest = res.latest_version || '';
        var clients = res.clients || [];
        var tasks = res.tasks || [];
        var running = tasks.length && tasks[0].status === 'running';
        var summary = '<span class="nps-inline-status ' + (res.update_error ? 'is-error' : 'is-ok') + '"><i class="fa ' +
            (res.update_error ? 'fa-exclamation-circle' : 'fa-dot-circle') + '"></i> 最新版本 ' + escapeHtml(res.latest_version || '未知') + '</span>' +
            '<span class="nps-inline-status"><i class="fa fa-desktop"></i> 在线 NPC <strong>' + clients.length + '</strong></span>';
        if (res.update_error) summary += '<span class="nps-inline-status is-error">检测失败：' + escapeHtml(res.update_error) + '</span>';
        else if (res.latest_version && res.has_update) summary += '<span class="nps-inline-status is-warn">服务端有新版本</span>';
        $summary.html(summary);
        $('#npc_update_all').prop('disabled', running || !npcUpdateLatest || clients.length === 0);
        var $clients = $('#npc_update_clients').empty();
        if (!clients.length) {
            $clients.html('<div class="nps-npc-empty"><i class="fa fa-inbox"></i> 当前没有在线 NPC 客户端</div>');
        } else {
            $.each(clients, function (_, c) {
                var badge = c.outdated ? '<span class="nps-badge nps-badge-amber">可更新</span>' : '<span class="nps-badge nps-badge-green"><i class="fa fa-check"></i> 已是最新</span>';
                var disabled = running || !npcUpdateLatest ? ' disabled' : '';
                $clients.append('<div class="nps-npc-row">' +
                    '<div class="nps-npc-id">#' + c.client_id + '</div>' +
                    '<div class="nps-npc-main"><strong>' + escapeHtml(c.client_name || ('客户端 ' + c.client_id)) + '</strong><span>' + escapeHtml(c.addr || '') + '</span></div>' +
                    '<div class="nps-npc-ver"><span>版本</span><code>' + escapeHtml(c.version || '未知') + '</code></div>' + badge +
                    '<button type="button" class="nps-btn nps-btn-mini" onclick="npcPushUpdate(' + c.client_id + ')"' + disabled + '><i class="fa fa-cloud-download"></i> 更新</button>' +
                    '</div>');
            });
        }
        var $task = $('#npc_update_task').empty();
        if (tasks.length) {
            var t = tasks[0];
            var html = '<div class="nps-task-card"><div class="nps-task-head"><div><span class="nps-task-label">最近更新任务</span><strong>' + escapeHtml(t.target_version) + '</strong></div>' +
                '<span class="nps-badge ' + badgeClass(t.status) + '">' + escapeHtml(npcStageLabel(t.status)) + '</span></div>';
            $.each(t.clients || [], function (_, c) {
                html += '<div class="nps-task-row"><span class="nps-task-client">#' + c.client_id + ' ' + escapeHtml(c.client_name || '') + '</span>' +
                    '<span class="nps-task-ver">' + escapeHtml(c.version || '') + '</span>' +
                    '<span class="nps-badge ' + badgeClass(c.status) + '">' + escapeHtml(npcStageLabel(c.status)) + '</span>' +
                    '<span class="nps-task-msg">' + escapeHtml(c.message || '') + '</span></div>';
            });
            html += '</div>';
            $task.html(html);
        }
    }
    function npcUpdateCheck(force) {
        $('#update_check_result').show();
        $.ajax({
            url: baseUrl + '/index/checkupdate',
            type: 'GET',
            data: force ? { refresh: 1, _t: Date.now() } : { _t: Date.now() },
            dataType: 'json',
            cache: false,
            success: function (res) {
                $('#update_latest, #update_available, #update_failed').hide();
                if (res.status == 1 && res.has_update) {
                    $('#update_latest_version').text(res.latest_version);
                    if (res.release_url) $('#update_available').attr('href', res.release_url);
                    $('#update_available').show();
                } else if (res.status == 1) {
                    $('#update_latest').show();
                } else {
                    $('#update_failed').attr('title', res.msg || '').show();
                }
            },
            error: function () { $('#update_failed').attr('title', '网络请求失败').show(); }
        });
        if ($('#npc_update_summary').length) {
            $.ajax({
                url: baseUrl + '/index/npcupdatestatus',
                type: 'GET', dataType: 'json', cache: false,
                success: updateNpcPanel,
                error: function () { $('#npc_update_summary').text('获取 NPC 更新状态失败'); }
            });
        }
    }
    function npcPushUpdate(clientId) {
        if (!npcUpdateLatest) { alert('尚未检测到可用版本，请先点击检测更新'); return; }
        var who = clientId ? ('客户端 #' + clientId) : '全部在线 NPC 客户端';
        if (!confirm('确定向 ' + who + ' 下发更新到 ' + npcUpdateLatest + ' 吗？更新过程中对应隧道会短暂断开。')) return;
        $.ajax({
            url: baseUrl + '/index/npcupdate',
            type: 'POST',
            data: { client_id: clientId || 0, version: npcUpdateLatest },
            dataType: 'json',
            success: function (res) {
                if (res.status != 1) alert(res.msg || '下发失败');
                setTimeout(function () { npcUpdateCheck(false); }, 300);
            },
            error: function () { alert('下发更新请求失败'); }
        });
    }
    window.npcUpdateCheck = npcUpdateCheck;
    window.npcPushUpdate = npcPushUpdate;

    $(function () {
        updateLive(boot.current);
        initCharts();
        if (boot.systemInfoDisplay && document.getElementById('load')) {
            loadMetrics('today', false);
        }
        $(document).on('click', '.nps-range-btn', function () {
            var range = $(this).data('range');
            if (range === metricState.range && metricState.loaded) return;
            loadMetrics(range, true);
        });
        $('#metricsRefreshBtn').on('click', function () { loadMetrics(metricState.range, true); });
        var resizeTimer = null;
        window.addEventListener('resize', function () {
            clearTimeout(resizeTimer);
            resizeTimer = setTimeout(function () {
                $.each(charts, function (_, chart) { if (chart) chart.resize(); });
            }, 120);
        });
        npcUpdateCheck(false);
        setInterval(function () {
            if (document.hidden) return;
            if (boot.systemInfoDisplay && document.getElementById('load')) loadMetrics(metricState.range, false);
        }, 60000);
        setInterval(function () {
            if (document.hidden || !$('#npc_update_summary').length) return;
            $.ajax({
                url: baseUrl + '/index/npcupdatestatus',
                type: 'GET', dataType: 'json', cache: false,
                success: updateNpcPanel
            });
        }, 3000);
    });
})(jQuery);
