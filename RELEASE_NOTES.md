修复 Web 备份恢复时脚本版本快照丢失的问题，恢复后版本历史/Diff/回滚恢复正常。

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.0
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.0
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
