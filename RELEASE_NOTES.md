执行中心移除「今日平均耗时」统计卡，仅保留「今日成功率」，回到 4 卡一行布局（中英 i18n 同步）

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.6
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.6
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
