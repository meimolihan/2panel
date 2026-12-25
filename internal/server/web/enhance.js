/* 2panel A/B/C enhancement layer.
   Appended as a separate embedded asset so the existing single-page app keeps
   its original functions; request()/open* wrappers add advanced fields without
   rewriting the legacy closures. */
(function () {
  'use strict';

  var currentScriptID = 0;
  var execPage = 1;

  function h(html) {
    var box = document.createElement('div');
    box.innerHTML = html.trim();
    return box.firstElementChild;
  }
  function q(id) { return document.getElementById(id); }
  function val(id, fallback) {
    var el = q(id);
    return el ? el.value : (fallback || '');
  }
  function setVal(id, value) {
    var el = q(id);
    if (el) el.value = value == null ? '' : value;
  }
  function checked(id) {
    var el = q(id);
    return el ? !!el.checked : false;
  }
  function num(id) {
    var n = parseInt(val(id) || '0', 10);
    return isNaN(n) ? 0 : n;
  }

  function injectCSS() {
    if (q('abcEnhanceStyle')) return;
    var style = document.createElement('style');
    style.id = 'abcEnhanceStyle';
    style.textContent = [
      '.abc-section{margin:18px 0 8px;padding-top:12px;border-top:1px solid var(--border-soft);font-weight:600;color:var(--text-secondary)}',
      '.abc-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}',
      '@media (max-width:760px){.abc-grid{grid-template-columns:1fr}}',
      '.abc-checks{display:flex;flex-wrap:wrap;gap:10px 14px}',
      '.abc-mini{font-size:12px;color:var(--text-tertiary);line-height:1.6}',
      '#panelExec .abc-trend{display:flex;align-items:flex-end;gap:4px;height:110px;padding:8px 4px}',
      '#panelExec .abc-bar{flex:1;min-width:8px;border-radius:4px 4px 2px 2px;background:linear-gradient(180deg,var(--primary),rgba(108,191,148,.35));position:relative}',
      '#panelExec .abc-bar.bad{background:linear-gradient(180deg,var(--danger),rgba(224,143,149,.35))}',
      '#panelExec .abc-bar span{position:absolute;left:50%;top:-18px;transform:translateX(-50%);font-size:10px;color:var(--text-tertiary)}',
      '#panelExec .abc-bar em{position:absolute;left:50%;bottom:-18px;transform:translateX(-50%);font-style:normal;font-size:9px;color:var(--text-tertiary)}',
      '.abc-version-add{color:var(--success)}',
      '.abc-version-del{color:var(--danger)}',
      '.abc-version-keep{color:var(--text-tertiary)}',
      '.abc-code{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:12px;white-space:pre-wrap;background:var(--bg-code);border-radius:8px;padding:10px;max-height:320px;overflow:auto}',
      /* 追加层 Q · 执行中心 5 卡布局与成功率副文案（append-only，双主题共用） */
      '#panelExec .stats{grid-template-columns:repeat(auto-fit,minmax(190px,1fr));align-items:stretch}',
      '#panelExec .stat-card:last-child::before{background:linear-gradient(180deg,var(--fx-cyan),var(--fx-violet))}',
      '#panelExec .stat-hint{font-size:11px;line-height:1.3;margin-top:3px;color:var(--fx-muted);font-variant-numeric:tabular-nums;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}',
      '@media (max-width:767px){#panelExec .stats{grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}}',
      '@media (max-width:767px){#panelExec .stats .stat-card:last-child{grid-column:1/-1}}'
    ].join('\n');
    document.head.appendChild(style);
  }

  function injectJobAdvanced() {
    if (q('abcJobAdvanced')) return;
    var host = q('editMask');
    if (!host) return;
    var anchor = host.querySelector('.form-row .hint');
    var block = h('<details class="adv-fold" id="abcJobAdvanced">' +
      '<summary><span class="adv-fold-label" data-i18n="高级选项">高级选项</span>' +
      '<span class="adv-fold-hint" data-i18n="重试/并发/依赖/HTTP/通知等，大多数用户无需设置">重试/并发/依赖/HTTP/通知等，大多数用户无需设置</span>' +
      '<span class="adv-fold-arrow">▾</span></summary>' +
      '<div class="adv-fold-body">' +
      '<div class="abc-section">执行策略（A）</div>' +
      '<div class="abc-grid">' +
      '<div class="form-row"><label>失败重试次数</label><input id="abc_retryTimes" type="number" min="0" max="10"></div>' +
      '<div class="form-row"><label>重试等待（秒）</label><input id="abc_retryInterval" type="number" min="0" max="3600"></div>' +
      '<div class="form-row"><label>重试退避</label><select id="abc_retryBackoff"><option value="fixed">固定间隔</option><option value="exponential">指数退避</option></select></div>' +
      '<div class="form-row"><label>并发策略</label><select id="abc_concurrency"><option value="skip">跳过（单实例）</option><option value="queue">排队</option><option value="parallel">允许并行</option><option value="replace">替换旧实例</option></select></div>' +
      '<div class="form-row"><label>最大并行数</label><input id="abc_maxConcurrent" type="number" min="1" max="32"></div>' +
      '<div class="form-row"><label>排队上限</label><input id="abc_queueLimit" type="number" min="0" max="100"></div>' +
      '<div class="form-row"><label>排队超时（秒）</label><input id="abc_queueTimeout" type="number" min="0" max="86400"></div>' +
      '<div class="form-row"><label>漏跑补偿</label><select id="abc_misfire"><option value="skip">不补跑</option><option value="latest">只补最近一次</option><option value="all">补全部（限窗口）</option></select></div>' +
      '<div class="form-row"><label>补偿时间窗（秒）</label><input id="abc_misfireWindow" type="number" min="0" max="604800"></div>' +
      '</div>' +
      '<div class="abc-section">任务依赖（A）</div>' +
      '<div class="abc-grid">' +
      '<div class="form-row"><label>成功后执行任务 ID</label><input id="abc_onSuccess" placeholder="如 2,5"></div>' +
      '<div class="form-row"><label>失败后执行任务 ID</label><input id="abc_onFailure" placeholder="如 7"></div>' +
      '<div class="form-row"><label>完成后执行任务 ID</label><input id="abc_onFinish" placeholder="如 9"></div>' +
      '</div>' +
      '<div class="abc-section">HTTP 请求（B）</div>' +
      '<div id="abcHttpWrap">' +
      '<div class="abc-grid">' +
      '<div class="form-row"><label>Method</label><select id="abc_httpMethod"><option value="">GET（默认）</option><option>POST</option><option>PUT</option><option>PATCH</option><option>DELETE</option><option>HEAD</option><option>OPTIONS</option></select></div>' +
      '<div class="form-row"><label>期望状态码</label><input id="abc_httpExpect" placeholder="200-299 或 200,204"></div>' +
      '</div>' +
      '<div class="form-row"><label>Headers（每行 Key: Value）</label><textarea id="abc_httpHeaders" style="min-height:70px"></textarea></div>' +
      '<div class="form-row"><label>Body</label><textarea id="abc_httpBody" style="min-height:70px"></textarea></div>' +
      '<div class="form-grid"><div class="form-row"><label>响应断言</label><input id="abc_httpAssert" placeholder="contains:ok / regex:... / json:data.id=1"></div>' +
      '<div class="form-row"><label>TLS</label><div class="abc-checks"><label><input id="abc_httpInsecure" type="checkbox"> 跳过证书校验</label></div></div></div>' +
      '</div>' +
      '<div class="abc-section">脚本参数 / 通知（B/C）</div>' +
      '<div class="form-row"><label>脚本参数值 JSON</label><textarea id="abc_paramValues" placeholder=\'{"target":"/data"}\' style="min-height:64px"></textarea></div>' +
      '<div class="abc-grid">' +
      '<div class="form-row"><label>通知事件</label><div class="abc-checks">' +
      '<label><input type="checkbox" class="abc_notify_event" value="success" checked> 成功</label>' +
      '<label><input type="checkbox" class="abc_notify_event" value="failure" checked> 失败</label>' +
      '<label><input type="checkbox" class="abc_notify_event" value="retry"> 重试</label>' +
      '<label><input type="checkbox" class="abc_notify_event" value="recovery"> 恢复</label></div></div>' +
      '<div class="form-row"><label>通知渠道 ID</label><input id="abc_notifyChannels" placeholder="留空=全部渠道，可用逗号分隔"></div>' +
      '</div>' +
      '<div class="abc-mini">重试会生成独立执行记录和独立日志；依赖任务 ID 可在列表“任务名称”旁查看。</div>' +
      '</div></details>');
    if (anchor && anchor.parentElement) {
      anchor.parentElement.appendChild(block);
    } else {
      host.querySelector('.modal-body').appendChild(block);
    }
    var retryInput = q('f_retry');
    if (retryInput) {
      var row = retryInput.closest('.form-row');
      if (row) row.querySelector('label').textContent = '失败重试次数';
    }
  }

  function injectWatchAdvanced() {
    if (q('abcWatchAdvanced')) return;
    var host = q('watchEditMask');
    if (!host) return;
    // 常用项：递归子目录 / 忽略隐藏文件 —— 属于高频配置，提升到「监控路径」下方平铺显示。
    var scopeBox = q('watchCommonScope');
    if (scopeBox) {
      scopeBox.appendChild(h('<div class="form-grid">' +
        '<div class="form-row"><label data-i18n="递归子目录">递归子目录</label>' +
        '<div class="abc-checks"><label><input id="abc_w_recursive" type="checkbox" checked> <span data-i18n="开启">开启</span></label></div></div>' +
        '<div class="form-row"><label data-i18n="忽略隐藏文件">忽略隐藏文件</label>' +
        '<div class="abc-checks"><label><input id="abc_w_hidden" type="checkbox" checked> <span data-i18n="忽略">忽略</span></label></div></div>' +
        '</div>'));
    }
    var statusPane = q('watchPaneStatus');
    if (statusPane) {
      statusPane.appendChild(h('<details class="adv-fold" id="abcWatchFilterFold">' +
        '<summary><span class="adv-fold-label" data-i18n="高级过滤">高级过滤</span>' +
        '<span class="adv-fold-hint" data-i18n="稳定等待/文件大小过滤，大多数用户无需设置">稳定等待/文件大小过滤，大多数用户无需设置</span>' +
        '<span class="adv-fold-arrow">▾</span></summary><div class="adv-fold-body">' +
        '<div class="abc-grid">' +
        '<div class="form-row"><label>稳定等待（秒）</label><input id="abc_w_stable" type="number" min="0" max="120"></div>' +
        '<div class="form-row"><label>最小文件（字节）</label><input id="abc_w_min" type="number" min="0"></div>' +
        '<div class="form-row"><label>最大文件（字节）</label><input id="abc_w_max" type="number" min="0"></div>' +
        '</div></div></details>'));
    }
    var capPane = q('watchPaneCapacity');
    if (capPane) {
      capPane.appendChild(h('<div class="abc-grid">' +
        '<div class="form-row"><label>大小阈值（达到即触发）</label><div class="abc-checks"><input id="abc_w_sizeThreshold" type="number" min="0" step="any" placeholder="留空关闭" style="width:110px"><select id="abc_w_sizeThresholdUnit"><option value="mb">MB</option><option value="gb">GB</option></select></div></div>' +
        '<div class="form-row"><label>变化阈值（波动即触发）</label><div class="abc-checks"><input id="abc_w_sizeDelta" type="number" min="0" step="any" placeholder="留空关闭" style="width:110px"><select id="abc_w_sizeDeltaUnit"><option value="mb">MB</option><option value="gb">GB</option></select></div></div>' +
        '<div class="form-row"><label>变化方向</label><select id="abc_w_sizeDeltaDir"><option value="any">增加/减少都触发</option><option value="up">只增加触发（减少不触发）</option><option value="down">只减少触发（增加不触发）</option></select></div>' +
        '<div class="form-row"><label>稳定秒数（稳定后才触发）</label><input id="abc_w_sizeStable" type="number" min="0" max="86400" placeholder="0=满足即触发"></div>' +
        '<div class="form-row"><label>检查间隔（秒）</label><input id="abc_w_sizeInterval" type="number" min="10" max="86400"></div>' +
        '</div>' +
        '<div class="abc-mini">周期性统计监控路径下的目录大小（按隐藏/包含/排除规则求和，不套用单文件大小过滤）：达到大小阈值、或相对上次触发的变化达到阈值时，自动执行脚本（WATCH_EVENT=size-threshold / size-delta）。变化方向可限定只涨/只跌触发（对应模式下反方向波动不触发，参考点自动跟随谷/峰值）；稳定秒数要求大小持续不变该时长后才触发，过滤拷贝中的瞬时毛刺。可只填其一，也可同时填写；留空则关闭大小监控。</div>'));
    }
    var ruleBox = q('watchRuleAdvanced');
    if (ruleBox) {
      ruleBox.appendChild(h('<details class="adv-fold" id="abcWatchAdvanced">' +
        '<summary><span class="adv-fold-label" data-i18n="路径与运行规则">路径与运行规则</span>' +
        '<span class="adv-fold-hint" data-i18n="Glob/并发/通知等，大多数用户无需设置">Glob/并发/通知等，大多数用户无需设置</span>' +
        '<span class="adv-fold-arrow">▾</span></summary><div class="adv-fold-body">' +
        '<div class="abc-grid">' +
        '<div class="form-row"><label>并发/排队上限</label><input id="abc_w_queue" type="number" min="1" max="64"></div>' +
        '</div>' +
        '<div class="form-row"><label>包含 Glob（每行一条）</label><textarea id="abc_w_include" placeholder="**/*.log" style="min-height:60px"></textarea></div>' +
        '<div class="form-row"><label>排除 Glob（每行一条）</label><textarea id="abc_w_exclude" placeholder="*.tmp / **/.git/**" style="min-height:60px"></textarea></div>' +
        '<div class="abc-grid"><div class="form-row"><label>通知事件</label><input id="abc_w_notify" placeholder="success,failure,retry,recovery"></div>' +
        '<div class="form-row"><label>通知渠道 ID</label><input id="abc_w_channels" placeholder="留空=全部"></div></div>' +
        '</div></details>'));
    }
  }

  function injectScriptAdvanced() {
    if (q('abcScriptAdvanced')) return;
    var host = q('scriptMask');
    if (!host) return;
    var block = h('<details class="adv-fold" id="abcScriptAdvanced">' +
      '<summary><span class="adv-fold-label" data-i18n="高级选项">高级选项</span>' +
      '<span class="adv-fold-hint" data-i18n="参数/环境变量/执行器/通知等，大多数用户无需设置">参数/环境变量/执行器/通知等，大多数用户无需设置</span>' +
      '<span class="adv-fold-arrow">▾</span></summary><div class="adv-fold-body">' +
      '<div class="abc-section">参数、环境与版本（B）</div>' +
      '<div class="form-row"><label>参数定义 JSON</label><textarea id="abc_s_params" style="min-height:86px" placeholder=\'[{"key":"target","label":"目标","type":"text","required":true,"default":"/data"}]\'></textarea></div>' +
      '<div class="form-row"><label>环境变量 JSON（值可为密文，密码型自动加密）</label><textarea id="abc_s_env" style="min-height:70px" placeholder=\'{"API_TOKEN":"***"}\'></textarea></div>' +
      '<div class="abc-grid">' +
      '<div class="form-row"><label>执行器</label><input id="abc_s_executor" placeholder="bash"></div>' +
      '<div class="form-row"><label>工作目录</label><input id="abc_s_workdir"></div>' +
      '<div class="form-row"><label>超时（秒）</label><input id="abc_s_timeout" type="number" min="0"></div>' +
      '<div class="form-row"><label>修改说明</label><input id="abc_s_note" placeholder="生成版本快照时的说明"></div>' +
      '</div>' +
      '<div class="abc-grid"><div class="form-row"><label>通知事件</label><input id="abc_s_notify" placeholder="success,failure,retry,recovery"></div>' +
      '<div class="form-row"><label>通知渠道 ID</label><input id="abc_s_channels" placeholder="留空=全部"></div></div>' +
      '<div class="abc-checks"><button type="button" class="btn small" id="abc_s_versions">版本历史 / Diff / 回滚</button></div>' +
      '</div></details>');
    host.querySelector('.modal-body').appendChild(block);
    q('abc_s_versions').addEventListener('click', function () { openScriptVersions(); });
  }

  function injectNotifyPolicy() {
    if (q('abcNotifyPolicy')) return;
    var body = q('barkMask') && q('barkMask').querySelector('.modal-body');
    if (!body) return;
    body.appendChild(h('<div id="abcNotifyPolicy">' +
      '<div class="abc-section">多渠道与策略（C）</div>' +
      '<div class="form-row"><label>通知渠道 JSON</label><textarea id="abc_n_channels" style="min-height:110px" placeholder=\'[{"id":"bark","name":"Bark","type":"bark","enabled":true},{"id":"webhook","name":"通用 Webhook","type":"webhook","enabled":false,"url":"https://..."}]\'></textarea></div>' +
      '<div class="abc-grid">' +
      '<div class="form-row"><label>静默开始 HH:MM</label><input id="abc_n_start" placeholder="22:00"></div>' +
      '<div class="form-row"><label>静默结束 HH:MM</label><input id="abc_n_end" placeholder="07:00"></div>' +
      '<div class="form-row"><label>失败聚合阈值</label><input id="abc_n_threshold" type="number" min="1" max="20"></div>' +
      '<div class="form-row"><label>聚合窗口（秒）</label><input id="abc_n_window" type="number" min="30" max="86400"></div>' +
      '<div class="form-row"><label>通知重试次数</label><input id="abc_n_retries" type="number" min="0" max="5"></div>' +
      '<div class="form-row"><label>静默时段策略</label><div class="abc-checks"><label><input id="abc_n_silence" type="checkbox"> 启用静默</label><label><input id="abc_n_urgent" type="checkbox" checked> 静默仍发失败</label></div></div>' +
      '<div class="form-row"><label>事件开关</label><div class="abc-checks"><label><input id="abc_n_retry" type="checkbox" checked> 重试</label><label><input id="abc_n_recovery" type="checkbox" checked> 恢复</label></div></div>' +
      '</div>' +
      '<div class="abc-checks"><button type="button" class="btn small" id="abc_n_test">测试所选渠道</button></div>' +
      '</div>'));
    q('abc_n_test').addEventListener('click', testNotifyChannels);
  }

  function injectVersionModal() {
    if (q('abcVersionMask')) return;
    document.body.appendChild(h('<div class="modal-mask" id="abcVersionMask">' +
      '<div class="modal lg"><div class="modal-head"><h3>脚本版本历史</h3><span class="close" onclick="closeAbcVersions()">✕</span></div>' +
      '<div class="modal-body"><div class="abc-grid">' +
      '<div><div class="abc-section">版本列表</div><div id="abc_versionList" class="abc-code"></div></div>' +
      '<div><div class="abc-section">Diff</div><div class="abc-grid">' +
      '<div class="form-row"><label>从版本</label><input id="abc_diff_from" type="number" min="1"></div>' +
      '<div class="form-row"><label>到版本</label><input id="abc_diff_to" type="number" min="1"></div></div>' +
      '<button class="btn small" onclick="loadAbcDiff()">对比</button><div id="abc_diffView" class="abc-code" style="margin-top:8px"></div></div>' +
      '</div></div><div class="modal-foot"><button class="btn" onclick="closeAbcVersions()">关闭</button></div></div></div>'));
  }

  function injectExecPanel() {
    if (q('panelExec')) return;
    var tabs = document.querySelector('.tabs');
    if (tabs) {
      tabs.appendChild(h('<button class="tab" id="tabExec" onclick="switchTab(\'exec\')" data-i18n="执行中心">执行中心</button>'));
      // 动态注入的 Tab 若晚于页面 applyI18n，需即时应用当前语言
      var tabBtn = document.getElementById('tabExec');
      if (tabBtn && typeof window.t === 'function') tabBtn.textContent = window.t('执行中心');
    }
    var container = document.querySelector('.container');
    if (!container) return;
    container.appendChild(h('<div id="panelExec" style="display:none">' +
      '<div class="stats">' +
      '<div class="stat-card"><div><div class="stat-value" id="abc_run">-</div><div class="stat-label" data-i18n="运行中 / 排队">运行中 / 排队</div></div></div>' +
      '<div class="stat-card"><div><div class="stat-value" id="abc_today">-</div><div class="stat-label" data-i18n="今日成功 / 失败">今日成功 / 失败</div></div></div>' +
      '<div class="stat-card"><div><div class="stat-value" id="abc_p95">-</div><div class="stat-label" data-i18n="今日 P95 耗时">今日 P95 耗时</div></div></div>' +
      '<div class="stat-card"><div><div class="stat-value" id="abc_rate">-</div><div class="stat-label" data-i18n="今日成功率">今日成功率</div><div class="stat-hint" id="abc_rateHint">-</div></div></div>' +
      '<div class="stat-card"><div><div class="stat-value" id="abc_avg">-</div><div class="stat-label" data-i18n="今日平均耗时">今日平均耗时</div></div></div>' +
      '</div>' +
      '<div class="card"><div class="abc-section" style="margin-top:0" data-i18n="14 日趋势">14 日趋势</div><div class="abc-trend" id="abc_trend"></div>' +
      '<div class="toolbar" style="margin-top:24px">' +
      '<input id="abc_ex_info" data-i18n-ph="任务名 / 消息 / TaskID" placeholder="任务名 / 消息 / TaskID"><select id="abc_ex_kind"><option value="" data-i18n="全部类型">全部类型</option><option value="cronjob" data-i18n="计划任务">计划任务</option><option value="filewatch" data-i18n="文件监控">文件监控</option><option value="script" data-i18n="脚本">脚本</option></select>' +
      '<select id="abc_ex_status"><option value="" data-i18n="全部状态">全部状态</option><option value="success" data-i18n="成功">成功</option><option value="failed" data-i18n="失败">失败</option><option value="waiting" data-i18n="等待中">等待中</option><option value="running" data-i18n="执行中">执行中</option><option value="unexecuted" data-i18n="未执行">未执行</option></select>' +
      '<select id="abc_ex_trigger"><option value="" data-i18n="全部触发">全部触发</option><option value="cron" data-i18n="计划">计划</option><option value="manual" data-i18n="手动">手动</option><option value="dependency" data-i18n="依赖">依赖</option><option value="misfire" data-i18n="漏跑">漏跑</option></select>' +
      '<div class="spacer"></div><button class="btn" onclick="loadExecCenter()" data-i18n="刷新">刷新</button></div>' +
      '<table><thead><tr><th data-i18n="类型">类型</th><th data-i18n="任务">任务</th><th data-i18n="触发">触发</th><th data-i18n="尝试">尝试</th><th data-i18n="状态">状态</th><th data-i18n="开始时间">开始时间</th><th data-i18n="耗时">耗时</th><th data-i18n="消息">消息</th><th data-i18n="操作">操作</th></tr></thead><tbody id="abc_execBody"></tbody></table>' +
      '<div class="abc-section" data-i18n="日志检索">日志检索</div><div class="toolbar"><input id="abc_log_query" data-i18n-ph="关键字" placeholder="关键字"><button class="btn" onclick="searchExecLogs()" data-i18n="搜索">搜索</button></div>' +
      '<div id="abc_logHits" class="abc-code" style="margin-top:8px"></div>' +
      '</div></div>'));
    // 动态注入的节点不会被 load 时的 applyI18n 覆盖，需立即应用当前语言
    if (typeof window.applyI18n === 'function') window.applyI18n(document.getElementById('panelExec'));
  }

  function collectJobAdvanced() {
    var notifyEvents = [].slice.call(document.querySelectorAll('.abc_notify_event:checked')).map(function (x) { return x.value; }).join(',');
    return {
      retryTimes: num('f_retry'),
      retryInterval: num('abc_retryInterval'),
      retryBackoff: val('abc_retryBackoff', 'fixed'),
      concurrencyPolicy: val('abc_concurrency', 'skip'),
      maxConcurrent: num('abc_maxConcurrent'),
      queueLimit: num('abc_queueLimit'),
      queueTimeout: num('abc_queueTimeout'),
      misfirePolicy: val('abc_misfire', 'skip'),
      misfireWindow: num('abc_misfireWindow'),
      onSuccess: val('abc_onSuccess').trim(),
      onFailure: val('abc_onFailure').trim(),
      onFinish: val('abc_onFinish').trim(),
      method: val('abc_httpMethod'),
      headers: val('abc_httpHeaders'),
      body: val('abc_httpBody'),
      expectStatus: val('abc_httpExpect').trim(),
      assert: val('abc_httpAssert').trim(),
      insecure: checked('abc_httpInsecure'),
      paramValues: val('abc_paramValues').trim(),
      notifyEvents: notifyEvents,
      notifyChannels: val('abc_notifyChannels').trim()
    };
  }

  function fillJobAdvanced(data) {
    setVal('abc_retryInterval', data.retryInterval || 5);
    setVal('abc_retryBackoff', data.retryBackoff || 'fixed');
    setVal('abc_concurrency', data.concurrencyPolicy || 'skip');
    setVal('abc_maxConcurrent', data.maxConcurrent || 1);
    setVal('abc_queueLimit', data.queueLimit || 8);
    setVal('abc_queueTimeout', data.queueTimeout || 30);
    setVal('abc_misfire', data.misfirePolicy || 'skip');
    setVal('abc_misfireWindow', data.misfireWindow || 86400);
    setVal('abc_onSuccess', data.onSuccess || '');
    setVal('abc_onFailure', data.onFailure || '');
    setVal('abc_onFinish', data.onFinish || '');
    setVal('abc_httpMethod', (data.method || '').toUpperCase());
    setVal('abc_httpHeaders', data.headers || '');
    setVal('abc_httpBody', data.body || '');
    setVal('abc_httpExpect', data.expectStatus || '');
    setVal('abc_httpAssert', data.assert || '');
    if (q('abc_httpInsecure')) q('abc_httpInsecure').checked = !!data.insecure;
    setVal('abc_paramValues', data.paramValues || '');
    setVal('abc_notifyChannels', data.notifyChannels || '');
    var events = (data.notifyEvents || 'success,failure').split(',');
    [].slice.call(document.querySelectorAll('.abc_notify_event')).forEach(function (box) {
      box.checked = events.indexOf(box.value) >= 0;
    });
  }

  function bytesOfSize(numId, unitId) {
    var n = parseFloat(q(numId) ? q(numId).value : '');
    if (!n || n <= 0) return 0;
    var unit = (q(unitId) && q(unitId).value) || 'mb';
    return Math.round(n * (unit === 'gb' ? 1073741824 : 1048576));
  }

  function fillSizeBytes(numId, unitId, bytes) {
    if (!q(numId)) return;
    if (!bytes || bytes <= 0) {
      q(numId).value = '';
      if (q(unitId)) q(unitId).value = 'mb';
      return;
    }
    if (bytes % 1073741824 === 0) {
      q(numId).value = bytes / 1073741824;
      if (q(unitId)) q(unitId).value = 'gb';
      return;
    }
    q(numId).value = Math.round(bytes / 1048576 * 100) / 100;
    if (q(unitId)) q(unitId).value = 'mb';
  }

  function collectWatchAdvanced() {
    return {
      recursive: checked('abc_w_recursive'),
      includePatterns: val('abc_w_include'),
      excludePatterns: val('abc_w_exclude'),
      stableSeconds: num('abc_w_stable'),
      queueLimit: num('abc_w_queue') || 4,
      ignoreHidden: checked('abc_w_hidden'),
      minFileSize: num('abc_w_min'),
      maxFileSize: num('abc_w_max'),
      sizeThreshold: bytesOfSize('abc_w_sizeThreshold', 'abc_w_sizeThresholdUnit'),
      sizeDelta: bytesOfSize('abc_w_sizeDelta', 'abc_w_sizeDeltaUnit'),
      sizeDeltaDir: val('abc_w_sizeDeltaDir', 'any'),
      sizeStableSeconds: num('abc_w_sizeStable'),
      sizeInterval: num('abc_w_sizeInterval') || 300,
      notifyEvents: val('abc_w_notify').trim(),
      notifyChannels: val('abc_w_channels').trim()
    };
  }

  function fillWatchAdvanced(data) {
    if (q('abc_w_recursive')) q('abc_w_recursive').checked = data.recursive !== false;
    setVal('abc_w_include', data.includePatterns || '');
    setVal('abc_w_exclude', data.excludePatterns || '');
    setVal('abc_w_stable', data.stableSeconds || 0);
    setVal('abc_w_queue', data.queueLimit || 4);
    if (q('abc_w_hidden')) q('abc_w_hidden').checked = data.ignoreHidden !== false;
    setVal('abc_w_min', data.minFileSize || 0);
    setVal('abc_w_max', data.maxFileSize || 0);
    fillSizeBytes('abc_w_sizeThreshold', 'abc_w_sizeThresholdUnit', data.sizeThreshold || 0);
    fillSizeBytes('abc_w_sizeDelta', 'abc_w_sizeDeltaUnit', data.sizeDelta || 0);
    setVal('abc_w_sizeDeltaDir', data.sizeDeltaDir || 'any');
    setVal('abc_w_sizeStable', data.sizeStableSeconds || 0);
    setVal('abc_w_sizeInterval', data.sizeInterval || 300);
    setVal('abc_w_notify', data.notifyEvents || 'success,failure');
    setVal('abc_w_channels', data.notifyChannels || '');
  }

  function collectScriptAdvanced() {
    return {
      params: val('abc_s_params').trim(),
      env: val('abc_s_env').trim(),
      executor: val('abc_s_executor').trim() || 'bash',
      workDir: val('abc_s_workdir').trim(),
      timeout: num('abc_s_timeout'),
      notifyEvents: val('abc_s_notify').trim(),
      notifyChannels: val('abc_s_channels').trim(),
      changeNote: val('abc_s_note').trim()
    };
  }

  function fillScriptAdvanced(data) {
    setVal('abc_s_params', data.params || '');
    setVal('abc_s_env', data.env || '');
    setVal('abc_s_executor', data.executor || 'bash');
    setVal('abc_s_workdir', data.workDir || '');
    setVal('abc_s_timeout', data.timeout || 0);
    setVal('abc_s_notify', data.notifyEvents || 'success,failure');
    setVal('abc_s_channels', data.notifyChannels || '');
    setVal('abc_s_note', '');
  }

  function wrapRequest() {
    var orig = window.request;
    if (!orig) return;
    window.request = async function (url, method, body) {
      if (body && typeof body === 'object') {
        if ((url === '/api/cronjobs' || url === '/api/cronjobs/update') && body.name && body.type) {
          Object.assign(body, collectJobAdvanced());
        } else if (url === '/api/scripts/create' || url === '/api/scripts/update') {
          Object.assign(body, collectScriptAdvanced());
        } else if (url === '/api/filewatchs' || url === '/api/filewatchs/update') {
          Object.assign(body, collectWatchAdvanced());
        }
      }
      return orig(url, method, body);
    };
  }

  function wrapJob() {
    var origOpen = window.openEdit;
    window.openEdit = async function (id) {
      await origOpen(id);
      try {
        var data = await window.request('/api/cronjobs/load/info', 'POST', { id: id });
        fillJobAdvanced(data);
      } catch (e) {}
    };
    var origCreate = window.openCreate;
    window.openCreate = function () {
      origCreate();
      fillJobAdvanced({});
    };
    var origReset = window.resetForm;
    if (origReset) {
      window.resetForm = function () {
        origReset();
        fillJobAdvanced({});
      };
    }
  }

  function wrapScript() {
    var origOpen = window.openScriptEdit;
    window.openScriptEdit = async function (id) {
      currentScriptID = id;
      await origOpen(id);
      try {
        var data = await window.request('/api/scripts/load/info', 'POST', { id: id });
        fillScriptAdvanced(data);
      } catch (e) {}
    };
    var origCreate = window.openScriptCreate;
    window.openScriptCreate = function () {
      currentScriptID = 0;
      origCreate();
      fillScriptAdvanced({});
    };
  }

  function wrapWatch() {
    var origOpen = window.openWatchEdit;
    window.openWatchEdit = async function (id) {
      await origOpen(id);
      try {
        var data = await window.request('/api/filewatchs/load/info', 'POST', { id: id });
        fillWatchAdvanced(data);
      } catch (e) {}
    };
    var origCreate = window.openWatchCreate;
    window.openWatchCreate = function () {
      origCreate();
      fillWatchAdvanced({});
    };
  }

  function wrapTabs() {
    var orig = window.switchTab;
    window.switchTab = function (tab) {
      if (tab === 'exec') {
        q('tabCron').className = 'tab';
        q('tabScript').className = 'tab';
        q('tabWatch').className = 'tab';
        q('tabExec').className = 'tab active';
        q('panelCron').style.display = 'none';
        q('panelScript').style.display = 'none';
        q('panelWatch').style.display = 'none';
        q('panelExec').style.display = 'block';
        loadExecCenter();
        return;
      }
      if (q('tabExec')) q('tabExec').className = 'tab';
      if (q('panelExec')) q('panelExec').style.display = 'none';
      orig(tab);
    };
  }

  function wrapBark() {
    var origOpen = window.openBark;
    window.openBark = async function () {
      await origOpen();
      try {
        var channels = await window.request('/api/notify/channels/load', 'POST', {});
        setVal('abc_n_channels', JSON.stringify(channels || [], null, 2));
        var policy = await window.request('/api/notify/policy/load', 'POST', {});
        setVal('abc_n_start', policy.silenceStart || '22:00');
        setVal('abc_n_end', policy.silenceEnd || '07:00');
        setVal('abc_n_threshold', policy.failureThreshold || 1);
        setVal('abc_n_window', policy.aggregateWindow || 300);
        setVal('abc_n_retries', policy.retries == null ? 2 : policy.retries);
        q('abc_n_silence').checked = !!policy.silenceEnabled;
        q('abc_n_urgent').checked = policy.allowFailureDuringSilence !== false;
        q('abc_n_retry').checked = policy.sendRetry !== false;
        q('abc_n_recovery').checked = policy.sendRecovery !== false;
      } catch (e) {}
    };
    var origSave = window.saveBark;
    window.saveBark = async function () {
      await origSave();
      try {
        var channels = JSON.parse(val('abc_n_channels') || '[]');
        await window.request('/api/notify/channels/save', 'POST', channels);
        await window.request('/api/notify/policy/save', 'POST', {
          silenceEnabled: checked('abc_n_silence'),
          silenceStart: val('abc_n_start'),
          silenceEnd: val('abc_n_end'),
          failureThreshold: num('abc_n_threshold') || 1,
          aggregateWindow: num('abc_n_window') || 300,
          sendRetry: checked('abc_n_retry'),
          sendRecovery: checked('abc_n_recovery'),
          retries: num('abc_n_retries'),
          allowFailureDuringSilence: checked('abc_n_urgent')
        });
      } catch (e) {
        window.toast && toast('通知渠道/策略保存失败：' + e.message, 'error');
      }
    };
  }

  window.testNotifyChannels = async function () {
    try {
      var channels = JSON.parse(val('abc_n_channels') || '[]');
      await window.request('/api/notify/channels/save', 'POST', channels);
      await window.request('/api/notify/channels/test', 'POST', { kind: 'info', title: '2Panel 渠道测试', content: '多渠道配置正常', channels: [] });
      toast('测试通知已发送', 'success');
    } catch (e) {
      toast('测试失败：' + e.message, 'error');
    }
  };

  window.openScriptVersions = async function () {
    if (!currentScriptID) return toast('请先打开已有脚本', 'error');
    try {
      var items = await window.request('/api/scripts/versions', 'POST', { id: currentScriptID });
      q('abcVersionMask').classList.add('show');
      q('abc_versionList').innerHTML = (items || []).map(function (v) {
        return '<div style="margin:8px 0"><b>v' + v.version + '</b> · ' + (v.createdAt || '') +
          '<div>' + (v.changeNote || '') + '</div>' +
          '<button class="btn small" onclick="rollbackAbcVersion(' + v.version + ')">回滚到 v' + v.version + '</button>' +
          '<button class="btn small" onclick="setAbcDiff(' + v.version + ')">作为 Diff 终点</button></div>';
      }).join('') || '暂无版本';
      if (items && items.length) {
        setVal('abc_diff_to', items[0].version);
        setVal('abc_diff_from', items[Math.min(1, items.length - 1)].version);
      }
    } catch (e) {
      toast(e.message, 'error');
    }
  };
  window.closeAbcVersions = function () { q('abcVersionMask').classList.remove('show'); };
  window.setAbcDiff = function (version) { setVal('abc_diff_to', version); };
  window.loadAbcDiff = async function () {
    try {
      var diff = await window.request('/api/scripts/versions/diff', 'POST', {
        id: currentScriptID,
        from: num('abc_diff_from'),
        to: num('abc_diff_to')
      });
      q('abc_diffView').innerHTML = (diff.lines || []).map(function (line) {
        return '<div class="abc-version-' + line.kind + '">' + (line.kind === 'add' ? '+' : line.kind === 'del' ? '-' : ' ') + ' ' + esc(line.text) + '</div>';
      }).join('');
    } catch (e) {
      toast(e.message, 'error');
    }
  };
  window.rollbackAbcVersion = async function (version) {
    if (!confirm('确定回滚到 v' + version + ' 吗？会生成新的版本快照。')) return;
    try {
      await window.request('/api/scripts/versions/rollback', 'POST', { id: currentScriptID, version: version, changeNote: 'rollback to v' + version });
      toast('已回滚并生成新版本', 'success');
      window.openScriptVersions();
    } catch (e) {
      toast(e.message, 'error');
    }
  };

  // 执行中心的枚举值（后端返回英文）在此映射为可翻译的中文 key
  var EXEC_KIND = { cronjob: '计划任务', filewatch: '文件监控', script: '脚本' };
  var EXEC_STATUS = { success: '成功', failed: '失败', waiting: '等待中', running: '执行中', unexecuted: '未执行' };
  var EXEC_TRIGGER = { cron: '计划', manual: '手动', dependency: '依赖', misfire: '漏跑' };
  function execLabel(map, v, fallback) {
    if (!v) return '-';
    return (typeof window.t === 'function') ? window.t(map[v] || v) : (map[v] || v || fallback);
  }

  window.loadExecCenter = async function () {
    try {
      var stats = await window.request('/api/execution/stats', 'POST', {});
      q('abc_run').textContent = (stats.running || 0) + ' / ' + (stats.queued || 0);
      q('abc_today').textContent = (stats.todaySuccess || 0) + ' / ' + (stats.todayFailed || 0);
      // 方案 A：今日成功率（由已有 todaySuccess / todayFailed 计算，无记录显示破折号）
      var ok = stats.todaySuccess || 0, fail = stats.todayFailed || 0, total = ok + fail;
      q('abc_rate').textContent = total > 0 ? Math.round(ok / total * 100) + '%' : '—';
      q('abc_rateHint').textContent = total > 0 ? ok + ' / ' + total :
        (typeof window.t === 'function' ? window.t('暂无执行记录') : '暂无执行记录');
      var trend = stats.trend || [];
      // 方案 B：今日平均耗时（与 P95 同源同口径，含 interval>0 的成功与失败记录）
      q('abc_avg').textContent = trend.length && trend[trend.length - 1].avgMs > 0
        ? Math.round(trend[trend.length - 1].avgMs) + ' ms' : '—';
      if (trend.length) {
        q('abc_p95').textContent = Math.round(trend[trend.length - 1].p95Ms || 0) + ' ms';
        var max = Math.max.apply(null, trend.map(function (p) { return p.success + p.failed || 1; }));
        q('abc_trend').innerHTML = trend.map(function (p) {
          var height = Math.max(8, Math.round((p.success + p.failed) / max * 80));
          return '<div class="abc-bar' + (p.failed > p.success ? ' bad' : '') + '" style="height:' + height + 'px"><span>' + (p.success + p.failed) + '</span><em>' + p.date.slice(5) + '</em></div>';
        }).join('');
      }
      var page = await window.request('/api/execution/search', 'POST', {
        page: 1,
        pageSize: 20,
        info: val('abc_ex_info'),
        kind: val('abc_ex_kind'),
        status: val('abc_ex_status'),
        trigger: val('abc_ex_trigger')
      });
      var items = (page && page.items) || [];
      q('abc_execBody').innerHTML = items.map(function (r) {
        return '<tr><td>' + esc(execLabel(EXEC_KIND, r.kind, '')) + '</td><td title="' + escAttr(r.taskID || '') + '">' + esc(r.name || '-') + '</td><td>' + esc(execLabel(EXEC_TRIGGER, r.trigger, '')) +
          '</td><td>' + (r.attempt || 1) + '/' + (r.maxAttempts || 1) + '</td><td>' + esc(execLabel(EXEC_STATUS, r.status, '')) + '</td><td>' + esc(r.startTime || '') +
          '</td><td>' + Math.round(r.interval || 0) + ' ms</td><td title="' + escAttr(r.message || '') + '">' + esc((r.message || '').slice(0, 48)) +
          '</td><td><button class="btn small" onclick="execLog(\'' + escAttr(r.taskID || '') + '\')">' + (typeof window.t === 'function' ? window.t('日志') : '日志') + '</button> ' +
          '<button class="btn small" onclick="execAct(\'stop\',\'' + escAttr(r.kind) + '\',' + (r.id || 0) + ',\'' + escAttr(r.taskID || '') + '\')">' + (typeof window.t === 'function' ? window.t('停止') : '停止') + '</button> ' +
          '<button class="btn small" onclick="execAct(\'rerun\',\'' + escAttr(r.kind) + '\',' + (r.id || 0) + ',\'' + escAttr(r.taskID || '') + '\')">' + (typeof window.t === 'function' ? window.t('重跑') : '重跑') + '</button></td></tr>';
      }).join('') || '<tr><td colspan="9">' + (typeof window.t === 'function' ? window.t('暂无执行记录') : '暂无执行记录') + '</td></tr>';
    } catch (e) {
      toast((typeof window.t === 'function' ? window.t('执行中心加载失败：') : '执行中心加载失败：') + e.message, 'error');
    }
  };

  window.execLog = async function (taskID) {
    if (!taskID) return;
    try {
      var content = await window.request('/api/execution/logs/export', 'POST', { taskID: taskID });
      q('abc_logHits').textContent = content || (typeof window.t === 'function' ? window.t('（空日志）') : '（空日志）');
    } catch (e) {
      toast(e.message, 'error');
    }
  };
  window.execAct = async function (action, kind, id, taskID) {
    try {
      await window.request('/api/execution/' + action, 'POST', { kind: kind, id: id, taskID: taskID });
      toast(action === 'stop'
        ? (typeof window.t === 'function' ? window.t('已停止') : '已停止')
        : (typeof window.t === 'function' ? window.t('已触发重跑') : '已触发重跑'), 'success');
      loadExecCenter();
    } catch (e) {
      toast(e.message, 'error');
    }
  };
  window.searchExecLogs = async function () {
    try {
      var hits = await window.request('/api/execution/logs/search', 'POST', { query: val('abc_log_query'), limit: 50 });
      // 日志行常带脚本输出的 ANSI 颜色码（\x1b[38;5;Nm 等），直接 esc() 会把
      // 转义序列残片显示成乱码；交给 index.html 的 ansiToHtml 渲染为彩色，
      // 全局缺失时退化为剥离转义序列，保证任何情况下不出现乱码。
      var render = (typeof window.ansiToHtml === 'function')
        ? window.ansiToHtml
        : function (s) { return esc(String(s == null ? '' : s).replace(/\u001b\[[0-9;?]*[A-Za-z@-~]/g, '')); };
      q('abc_logHits').innerHTML = (hits || []).map(function (hit) {
        return '<div>[' + esc(hit.taskID) + ':' + hit.line + '] ' + render(hit.text) + '</div>';
      }).join('') || (typeof window.t === 'function' ? window.t('没有匹配日志') : '没有匹配日志');
    } catch (e) {
      toast(e.message, 'error');
    }
  };

  // 切换语言时：执行中心的表格行是动态渲染的，需在执行 applyI18n 后重新拉取以刷新枚举文案
  function wrapRefreshI18n() {
    var orig = window.refreshI18n;
    if (typeof orig !== 'function') return;
    window.refreshI18n = function () {
      var result = orig.apply(this, arguments);
      var panel = q('panelExec');
      if (panel && panel.style.display === 'block' && typeof window.loadExecCenter === 'function') {
        try { window.loadExecCenter(); } catch (e) {}
      }
      return result;
    };
  }

  function boot() {
    injectCSS();
    injectJobAdvanced();
    injectWatchAdvanced();
    injectScriptAdvanced();
    injectNotifyPolicy();
    injectVersionModal();
    injectExecPanel();
    wrapRequest();
    wrapJob();
    wrapScript();
    wrapWatch();
    wrapTabs();
    wrapBark();
    wrapRefreshI18n();
    // 折叠条与常用项由本层在 DOMContentLoaded 之后注入，晚于主脚本的首次 applyI18n；
    // 这里只对我新增的标题/提示/常用项元素补一次翻译，确保英文环境首次加载即正确。
    if (window.t) {
      document.querySelectorAll('.adv-fold-label, .adv-fold-hint, #watchCommonScope [data-i18n]').forEach(function (el) {
        el.textContent = window.t(el.getAttribute('data-i18n') || el.textContent);
      });
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
