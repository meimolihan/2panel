修复升级后首次登录弹出空白确认框（深链接脏参数：确认框关闭后 ?m=dialogMask 残留，applyDeepLink 盲目恢复空弹窗；现仅恢复有内容填充函数的弹窗，瞬态弹窗不再进 URL）；编辑历史监控任务时默认聚焦实际启用的模式页（仅容量开启落容量监控页）

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.3.8
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.3.8
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
