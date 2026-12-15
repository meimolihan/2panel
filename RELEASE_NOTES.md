移动端界面适配优化（标签栏溢出、输入框宽度、触摸热区）；新增任务/脚本/监控三大编辑页采用渐进披露布局，高级字段折叠收纳；新增监控的递归子目录与忽略隐藏文件提升为常用项。

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.2
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.2
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
