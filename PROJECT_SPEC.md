# 《冷链遥测事件分流器》项目文档

本文给出项目的完整业务设计、数据与状态约束、模块及故障边界、验收方案和代码质量约束，作为实现与独立验收的统一依据。

## 一、完整业务设计：项目定位与业务目标
本项目从空目录实现一套可独立运行的 Go 服务，供冷链网关接入工程师、现场运维工程师和规则管理员使用。系统接收网关上报的温度、湿度及设备离线事件，根据站点、设备类型、指标阈值和版本化规则选择告警通道，并保存不可变的路由结果。核心价值是让接入人员能立即验证某条遥测事件会被送往哪个通道，同时保证相同 event_id 重试不会因规则变化产生不同结果。

真实使用者包括：接入工程师，通过事件模拟页面和 POST /v1/events 调试网关报文；规则管理员，通过页面维护、停用和追溯规则；现场运维人员，通过结果与历史页面调查漏报、误报和离线事件。系统面向单实例或小规模容器部署，不引入消息队列、分布式一致性、复杂权限体系或高并发集群。

## 二、核心业务闭环
1. 管理员填写操作者、站点条件、设备类型、指标、比较符、阈值、优先级和目标通道，创建规则或默认通道规则。
2. 服务生成逻辑规则 ID 和第一个不可变版本，同时写入变更记录。
3. 网关或事件模拟页面提交事件；服务完成格式、时间、字段组合和数值范围校验。
4. 服务在一个数据库事务内检查 event_id。首次出现时读取当前有效规则快照，完成匹配、排序和默认通道回退，保存事件及路由结果；重复编号直接返回首次保存的结果，不重新路由。
5. 明确匹配时返回选中规则、规则版本和通道；无阈值规则且无默认通道时保存 NO_ROUTE 结果并返回明确错误；非法输入不创建事件记录。
6. 工程师可按 event_id 查询结果，查看当时采用的规则版本、候选规则及决策原因；管理员可查看规则全部版本和变更历史。
7. 后续修改或停用规则只产生新版本，不影响既有事件结果，从而形成“配置—接入—决策—查询—追溯—调整”的完整闭环。

## 三、规则与路由语义
规则分为 threshold 和 default 两类。threshold 规则包含 site_selector、device_type_selector、metric、operator 和阈值；default 规则只负责在没有 threshold 匹配时提供通道。站点和设备类型选择器支持精确值或单独的 *，不支持正则表达式。

threshold 比较符支持 gt、gte、lt、lte、eq 和 between。between 使用 min_value 与 max_value，语义为闭区间 [min_value,max_value]；其他比较符使用 value。浮点比较直接依据解码后的有限数值，不设置隐式容差。候选规则必须同时满足启用状态、站点、设备类型、指标及阈值条件。

候选 threshold 规则按 priority 降序、逻辑规则 created_at 升序、rule_id 字典序升序排列，第一条胜出。修改规则不会改变逻辑规则 created_at，避免更新操作意外改变同优先级排序。只有不存在 threshold 候选时才查找 default 候选；default 候选也按 priority 降序、created_at 升序和 rule_id 升序选择。没有任何候选时产生 NO_ROUTE。结果中的 rule_id、rule_version、channel 和 decision_snapshot 一经保存不可修改。

## 四、数据模型：实体、字段与关系
1. rule_heads：rule_id 文本主键；current_version 正整数；created_at；created_by。每个逻辑规则一行。
2. rule_versions：id 自增主键；rule_id 外键；version；kind；site_selector；device_type_selector；metric；operator；value；min_value；max_value；priority；channel；enabled；change_note；created_at；created_by。rule_id 与 version 唯一。版本行只插入、不更新、不删除。
3. rule_changes：change_id；rule_id；from_version 可空；to_version；action，取 CREATE、UPDATE、DEACTIVATE、REACTIVATE；operator；changed_at；summary_json。它与规则版本同时事务提交。
4. events：event_id 文本主键；occurred_at；received_at；site_id；device_id；device_type；event_type；metric；value；unit；request_hash；canonical_payload_json；status，取 ROUTED 或 NO_ROUTE。
5. route_results：event_id 主键并外键关联 events；outcome；rule_id 和 rule_version 可空；channel 可空；reason_code；decision_snapshot_json；routed_at。每个已接收事件恰有一个结果。
6. duplicate_attempts：attempt_id；event_id；attempted_at；request_hash；payload_mismatch；request_id，用于记录重复投递但不改变原结果。
7. schema_migrations：version、applied_at，用于幂等升级数据库结构。

rule_heads 与 rule_versions 为一对多；事件与结果为一对一；结果可引用某个历史规则版本。外键启用，所有时间统一保存为 UTC RFC3339Nano 字符串。decision_snapshot_json 保存候选规则 ID、版本、排序键、回退情况及最终理由，便于解释但不替代结构化外键。

## 五、状态流转：事件校验与状态约束
请求体必须是 UTF-8 JSON，最大 64 KiB，禁止未知字段。event_id 长度 1～64，仅允许字母、数字、点、下划线、冒号和短横线；site_id、device_id、device_type 长度 1～64且不能为空。occurred_at 必须带时区、可解析，不能早于接收时间 90 天，也不能晚于服务器时间 5 分钟。

telemetry 事件的 metric 只能是 temperature 或 humidity。temperature 的 unit 必须为 C，value 必须在 -80～80；humidity 的 unit 必须为 %RH，value 必须在 0～100。offline 事件必须使用 metric=connectivity、value=0，unit 必须省略。数值不得为 NaN 或无穷大。字段组合不符返回 VALIDATION_FAILED，并指出 field 和 reason。

首次合法事件的状态只允许直接落为 ROUTED 或 NO_ROUTE，不设置无意义的中间状态。非法事件不持久化。相同 event_id 再次提交时，无论当前规则是否变化，都返回首次结果并标记 duplicate=true；若规范化载荷不同，同时返回 payload_mismatch=true 并写入 duplicate_attempts，但仍不得覆盖事件或重新计算。首次 NO_ROUTE 也具有幂等性，后续补建规则不会改变该 event_id 的原结果。

规则每次变更必须携带 expected_version 和 operator。版本不一致返回冲突，禁止丢失更新。停用通过新增 enabled=false 的版本完成；已停用规则可通过更新产生 enabled=true 的新版本。规则通道长度 1～128，priority 范围 0～1000。threshold 规则字段组合与指标合法范围必须在写入前校验；default 规则不得携带 metric、operator 或阈值。

## 六、HTTP API 契约
所有响应为 JSON，并带 request_id。成功响应统一包含 data；错误响应为 error 对象，字段为 code、message、field、details、request_id。解析失败使用 400；业务字段无效使用 422；资源不存在使用 404；版本冲突使用 409；请求体过大使用 413；数据库暂时繁忙使用 503；未知故障使用 500且不泄露 SQL 或文件路径。

GET /healthz：成功返回 200，data 包含 status=ok、database=ok、schema_version；数据库不可查询或不可写时返回 503。

POST /v1/rules：创建规则。输入包含 kind、site_selector、device_type_selector、metric、operator、value 或 min_value/max_value、priority、channel、operator_name、change_note；输出 201，包含 rule_id、version=1、enabled=true 和 created_at。

PUT /v1/rules/{rule_id}：输入 expected_version、全部目标规则字段、operator_name、change_note；服务不做局部拼接，而是校验后插入完整新版本。输出 200及新版本。不存在返回 RULE_NOT_FOUND；版本冲突返回 RULE_VERSION_CONFLICT，并在 details 中给出 expected_version 和 current_version。

POST /v1/rules/{rule_id}/deactivate：输入 expected_version、operator_name、change_note；输出新生成的停用版本。重复停用返回 RULE_ALREADY_INACTIVE，不制造相同版本。

GET /v1/rules：支持 enabled、kind、site、metric、limit、cursor，返回当前版本摘要和 next_cursor。GET /v1/rules/{rule_id} 返回当前版本；GET /v1/rules/{rule_id}/versions 返回按 version 降序排列的全部版本。

POST /v1/events：输入 event_id、occurred_at、site_id、device_id、device_type、event_type、metric、value、unit。首次成功路由返回 201，data 包含 event_id、outcome=ROUTED、channel、rule_id、rule_version、duplicate=false 和 reason；重复成功结果返回 200。首次或重复 NO_ROUTE 返回 422，错误 code=NO_ROUTE，同时 details 包含 event_id、outcome、duplicate 和已保存的 reason，确保调用方能区分非法请求与合法但无路由。非法事件返回 EVENT_INVALID 或 VALIDATION_FAILED。

GET /v1/results/{event_id}：返回事件、不可变路由结果和 decision_snapshot；不存在返回 RESULT_NOT_FOUND。GET /v1/results 支持 site_id、device_id、outcome、from、to、limit、cursor，按 received_at 降序分页。

GET /v1/history/rules：支持 rule_id、operator_name、action、from、to 和游标分页，返回变更记录及版本号。GET /v1/history/events/{event_id}/duplicates 返回该编号的重复尝试，用于识别网关重发和载荷冲突。

## 七、可操作前端
服务根路径提供嵌入式单页管理界面，使用原生 HTML、CSS 和 JavaScript，构建产物随 Go 二进制发布。页面包含：仪表盘，展示健康状态和近期 ROUTED、NO_ROUTE 数量；规则管理页，支持筛选、创建、编辑、停用、查看版本；事件模拟页，填写或载入示例事件并调用 POST /v1/events，清楚展示匹配规则、默认回退、重复和载荷不一致；结果查询页，按 event_id 或条件检索；变更历史页，展示操作者、动作、前后版本和备注。

表单前端校验只用于改善体验，后端仍执行完整校验。更新或停用前读取 current_version 并作为 expected_version 提交；发生 409 时页面提示规则已被他人修改并提供重新加载按钮。所有错误展示 code、message、field 和 request_id。页面不得使用静态伪数据，其列表、详情、提交、停用和历史操作必须真实调用上述 Go API。

## 八、持久化、启动与变更留存
采用 SQLite 和支持 linux/amd64、linux/arm64 的纯 Go 驱动，避免 CGO 平台构建差异。默认数据库路径固定为 /data/router.db；仅测试和 smoke 脚本允许通过 ROUTER_DB_PATH 指向临时目录。启动时创建数据库父目录、执行迁移、开启 foreign_keys、busy_timeout 和 WAL，然后进行建表写入探针。无法创建或写入数据库时进程必须非零退出，不能以仅内存模式降级。Docker 容器启动成功后 /data/router.db 必须已经存在并至少包含迁移记录。

规则版本、规则变更、事件和路由结果永久保留，不提供删除 API。后台维护任务只定期执行安全的 WAL checkpoint，并可清理超过 90 天的 duplicate_attempts；不得清理业务结果或规则历史。写事件、写结果必须在同一事务内完成；写规则版本、更新规则头和写变更记录也必须原子完成。SQLite busy 超过配置等待时间时返回可重试的 DATABASE_BUSY，不把部分结果返回给调用方。

## 九、模块边界与生产文件规划
目标为约 2600 行非测试 Go 有效代码、约 25 个生产 .go 文件，首次完整实现必须直接达到最终可验收规模。建议分布为：cmd/router/main.go 负责进程入口；internal/config 1 个文件；internal/app 2 个文件负责组装、生命周期和路由注册；internal/api 7 个文件分别负责健康、规则、事件、结果、历史、错误映射和中间件；internal/domain 3 个文件定义事件、规则和结果；internal/service 4 个文件实现路由、规则版本、事件幂等和查询；internal/store 5 个文件实现连接、迁移、规则仓储、事件结果仓储和审计仓储；internal/web 1 个文件嵌入前端；internal/jobs 1 个文件执行维护任务，共约 25 个生产文件。

依赖方向固定为 api→service→domain/store，store 不依赖 HTTP，domain 不依赖数据库。main 创建 config、store、service、API、前端和维护任务，保证所有生产模块进入真实启动路径。禁止仅为增加规模拆出单函数包装器、重复 DTO、未注册处理器、未调用工具包和空后台任务。Dockerfile、迁移 SQL、前端资源、脚本和测试不计入 Go 规模。

## 十、故障边界
客户端字段或规则配置错误由 API 层稳定映射为 4xx，不重试。数据库忙、磁盘只读和磁盘空间不足属于持久化故障；首次写入失败时不得留下只有 event 无 result 的状态。规则查询故障不得回退到默认内存规则。路由算法只处理已通过校验的领域对象；无法解释的规则数据视为内部数据损坏，返回 500并记录 rule_id/version。HTTP 服务设置读取、写入和空闲超时，限制请求体大小，恢复 panic 并记录 request_id。关闭信号到达后停止接收新请求，等待在途事务完成，再停止维护任务并关闭数据库。

## 十一、关键测试
单元测试覆盖：优先级降序；同优先级创建时间升序；最终 rule_id 稳定排序；站点和设备类型精确及通配匹配；gt/gte/lt/lte/eq/between 的阈值边界；温湿度上下限；离线字段组合；仅在无 threshold 候选时使用 default；无默认通道产生 NO_ROUTE；规则更新后旧版本仍可读取。

服务与仓储集成测试覆盖：首次事件原子保存；相同 event_id 返回相同规则版本；重复但不同载荷设置 payload_mismatch；首次 NO_ROUTE 的重复请求仍返回原 NO_ROUTE；expected_version 冲突；停用生成新版本；分页稳定；数据库 busy 错误映射；关闭并重新创建服务后仍能查询事件、结果和规则历史。

HTTP 测试覆盖状态码、错误 code、未知字段、超大请求、时间范围和 request_id。前端至少用自动化或轻量浏览器测试验证创建规则、模拟事件、查看结果和停用规则四条真实 API 交互。竞态测试执行 go test -race ./...；静态检查执行 go vet ./...。

## 十二、启动冒烟与验收场景
scripts/smoke_test.sh 必须使用 mktemp -d 创建临时数据目录，在退出、失败或信号时通过 trap 终止服务并删除临时目录。脚本以临时 ROUTER_DB_PATH 启动真实二进制，轮询 GET /healthz 直至成功或超时，确认数据库文件存在，再创建温度 threshold 规则和 default 规则，提交一条命中阈值的事件并校验通道，重复提交并校验 duplicate=true 和原 rule_version，提交一条仅命中默认通道的事件，查询结果和规则版本历史，最后验证数据库重启后结果仍存在。

Dockerfile 使用多阶段构建，按目标平台构建单一静态二进制，最终镜像仅启动该服务。服务固定监听 0.0.0.0:8080，Dockerfile 只 EXPOSE 8080；宿主机可映射任意端口。容器验收需挂载临时卷到 /data，启动后检查 /data/router.db 已创建且可写。

独立验收场景为：创建两个同时匹配的规则，验证高优先级胜出；优先级相同时验证更早创建者胜出；验证 gte 和 between 的闭区间边界；验证没有阈值匹配时进入默认通道；停用默认规则后新事件明确返回 NO_ROUTE；修改规则后使用旧 event_id 仍返回原结果而新 event_id 使用新版本；停止进程并用同一数据库重启后，规则版本、事件、结果和历史均保持一致；通过页面完成创建、模拟、查询、停用全过程。

## 十三、0→1 最终实现计划
1. 一次性建立 Go module、目录、配置、领域模型、SQLite 迁移和仓储事务能力。
2. 完成规则校验、版本化、乐观锁、停用和历史留存，再实现确定性匹配、默认回退、事件幂等及决策快照。
3. 完成全部 API、统一错误语义、分页、中间件、健康检查、优雅关闭和维护任务。
4. 完成可操作前端并逐项接入真实 API，不使用模拟数据。
5. 完成单元、集成、HTTP、重启持久化和前端关键交互测试，同时编写真实启动的 smoke_test.sh。
6. 完成多架构 Dockerfile、启动写入检查、README 操作说明和验收命令；执行格式化、vet、race、全量测试、冒烟及容器验证。
7. 首次生成即以约 2600 行有效生产 Go 代码和约 25 个生产 .go 文件交付完整最终版本，不把固定二次扩写作为流程阶段。最终计数必须严格大于 2000且小于5000行、严格大于20且小于50个生产 .go 文件；计数脚本排除 *_test.go、vendor、前端资源、空行和纯注释。若首次产物意外低于硬门槛，流水线只能按实际缺口补充已在本文定义且会被真实调用的业务、校验、查询或运维能力，并重新完成测试，不得加入死代码。

## 十四、Bug 数据要求与完成定义
在正确基线之外产出恰好 1 条可复现 Bug 数据记录，用于质量评估：BUG-001“between 上界被错误实现为排除边界时，value=max_value 未命中规则”。记录须包含复现请求、期望结果、错误结果、对应边界测试及修复说明；最终可运行主分支必须采用闭区间实现并通过该回归测试，Bug 样本不得以已知缺陷形式留在生产代码中。

完成定义是：服务和页面可启动；所有生产模块均有真实调用路径；API 契约及错误语义稳定；规则与事件历史可跨重启追溯；冒烟脚本和容器验收通过；关键测试全部通过；规模计数满足硬门槛；不存在复制粘贴填充、空实现、无调用模块或仅为行数存在的代码。

## 十五、代码质量与规模约束

不得用重复代码、死代码、空实现、无调用模块或无意义包装凑行数；每个生产文件、类型和函数都必须服务于文档中的真实业务路径，并由 API、业务服务、后台任务或启动流程实际使用。修改应保持 api→service→domain/store 的依赖方向，错误处理不得泄露 SQL、数据库路径或内部堆栈，所有持久化写入继续满足本文定义的事务原子性和不可变历史要求。

生产代码必须通过 `gofmt`、`go mod tidy`、`go build ./...`、`go test -count=1 ./...` 和 `go vet ./...`；冒烟测试必须启动真实二进制并验证健康检查、数据库创建、路由、幂等、默认回退、历史与重启持久化。非测试 Go 有效源码严格大于 2000 且小于 5000 行，非测试 `.go` 文件严格大于 20 且小于 50 个；不得通过复制粘贴、未调用代码、空壳模块或无业务价值的拆分满足规模门槛。

本阶段最终提醒：按上面的最终规模分多轮、小批量写文件，一次完成可启动、可验收的项目。
