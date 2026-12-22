修复服务重启后会话 token 失效导致的批量 401，备份/任务导出改为服务端直出消除 HTTP 下 blob 不安全警告，并完善登录态降级

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.3
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.3
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
