脚本仓库新增 4 张统计卡：脚本总数、分组数、累计执行、执行成功率（全量 total 口径，append-only 追加层 R，双主题与中英 i18n 同步）

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.7
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.7
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
