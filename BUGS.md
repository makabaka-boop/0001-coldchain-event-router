# 可复现 Bug 数据记录

## BUG-001：between 上界被错误实现为排除边界

- 状态：已修复，生产实现无已知缺陷。
- 缺陷模型：若将 `between` 写成 `value >= min_value && value < max_value`，上界会被错误排除。
- 复现规则：`metric=temperature`、`operator=between`、`min_value=2`、`max_value=8`、`channel=temperature-band`。
- 复现请求：

```json
{
  "event_id": "bug-001-max-boundary",
  "occurred_at": "2026-08-27T10:00:00+08:00",
  "site_id": "shanghai-01",
  "device_id": "sensor-001",
  "device_type": "reefer",
  "event_type": "telemetry",
  "metric": "temperature",
  "value": 8,
  "unit": "C"
}
```

- 期望结果：闭区间 `[2,8]` 包含 `8`，事件命中规则并路由到 `temperature-band`。
- 错误结果：事件没有成为 threshold 候选，可能错误回退到 default，或返回 `NO_ROUTE`。
- 对应回归测试：`internal/service/routing_test.go` 中的 `TestRouteBetweenIncludesBothBoundaries/max_boundary`。
- 修复说明：匹配表达式固定为 `event.Value >= min_value && event.Value <= max_value`；测试同时覆盖最小值、最大值和区间外数值。
