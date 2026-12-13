from pathlib import Path
import sys

pages = [('overview','模块概览'),('sim','SIM 卡管理'),('data','移动数据'),('radio','网络锁定'),('sms','短信'),('forward','短信转发'),('sip','SIP 语音网关'),('terminal','AT 终端'),('traffic','流量池')]
def update(source):
    source = ''.join(line for line in source.splitlines(True) if 'entry({"admin", "network", "modem", "phx_action"}' not in line)
    start = source.index('\t\tentry({"admin", "cellular"}')
    end = source.index('\t\tentry({"admin", "network", "modem"}',start)
    menu = '\t\tentry({"admin", "cellular"}, firstchild(), "蜂窝网络", 46).acl_depends = { "luci-app-modem" }\n'
    for i,(route,title) in enumerate(pages,1):
        menu += f'\t\tentry({{"admin", "cellular", "{route}"}}, view("modem/phx_cellular"), "{title}", {i*10})\n'
    menu += '\t\tentry({"admin", "cellular", "diagnostics"}, alias("admin", "cellular", "terminal"))\n'
    menu += '\t\tentry({"admin", "network", "modem", "phx_action"}, post("phxAction")).acl_depends = { "luci-app-modem" }\n'
    source = source[:start]+menu+source[end:]
    if 'function phxAction()' not in source:
        source = source.replace('function phxCellularStatus()', 'function phxAction()\n\tphx.action(uci)\nend\n\nfunction phxCellularStatus()')
    return source
if __name__ == '__main__':
    path=Path(sys.argv[1])
    path.write_text(update(path.read_text(encoding='utf8')),encoding='utf8',newline='\n')
