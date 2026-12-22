"""Local checks for a trusted LMS checkout. Commands never come from agent text."""
import os
from pathlib import Path
import shutil
import subprocess as sp
import secrets
from contextlib import contextmanager, nullcontext
import tempfile
from orchestrator.config import options
import time

BASE_CHECKS = {
    'api.test': ['go','test','-race','./...'],
    'api.build': ['go','build','./...'],
    'auth.node': ['node','--test','tests/auth.test.mjs'],
    'team.test': ['team','test'],
}
BROWSERS = {'browser.'+name: ['node',f'tests/{name}-browser.mjs']
            for name in ('auth','employees','structure','workspace')}
COMMANDS = {
    **BASE_CHECKS,
    'api.integration': ['go','test','-race','-count=1','-v','-run','^TestPostgresSessions$','.'],
    'db.schema': ['bash','scripts/check-schema.sh'],
    'db.auth': ['bash','scripts/check-auth-schema.sh'],
    'db.testing': ['bash','scripts/check-testing-schema.sh'],
    'admin.build': ['npm','run','build'],
    **BROWSERS,
}
CASES = {key:' '.join(cmd) for key,cmd in COMMANDS.items()}


def select(files):
    keys = set()
    for path in files:
        if path.startswith(('api/','postgres/','scripts/check-')):
            keys.update(('api.test','api.build','api.integration'))
        if path.startswith(('postgres/','scripts/check-')):
            keys.update(('db.schema','db.auth','db.testing'))
        if path.startswith(('admin/','tests/','portal/','nginx/','compose.yaml')):
            keys.update(('auth.node','admin.build',*BROWSERS))
        if 'auth' in path.lower() or path.startswith(('api/auth','api/account','api/store','api/password','api/config',
                            'api/limiter','api/main','api/cli','api/employees')):
            keys.update(('auth.node','admin.build','browser.auth'))
        if path.startswith('.orchestrator/'):
            keys.add('team.test')
    return [k for k in COMMANDS if k in keys]


def clean_env():
    return {k:v for k,v in os.environ.items()
            if k not in ('AUTH_TEST_DATABASE_URL','DB_PASSWORD','DATABASE_URL')
            and not k.startswith('PG')}


DB_CHECKS = {'api.integration','db.schema','db.auth','db.testing'}


def local_db():
    return (Path('target/llms-team/podman').is_file()
            and 'AUTH_TEST_DATABASE_URL' not in os.environ and 'LLMS_TEAM_DB' not in os.environ)


@contextmanager
def postgres():
    """Private rootless engine socket, random project and loopback port per run."""
    with tempfile.TemporaryDirectory(prefix='llms-db-') as tmp:
        folder = Path(tmp)
        socket = folder/'engine.sock'
        password = secrets.token_hex(24)
        project = 'llms-test-'+secrets.token_hex(6)
        config = folder/'compose.yaml'
        config.write_text("""services:
  db:
    image: docker.io/library/postgres:17-alpine
    environment:
      POSTGRES_USER: lms
      POSTGRES_DB: lms
      POSTGRES_PASSWORD: ${DB_PASSWORD:?}
    ports:
      - "127.0.0.1::5432"
    tmpfs:
      - /var/lib/postgresql/data
""")
        runtime = {k:v for k,v in clean_env().items()
                   if not k.startswith(('COMPOSE_', 'DOCKER_', 'CONTAINER_'))}
        settings = dict(DOCKER_HOST='unix://'+str(socket),COMPOSE_FILE=str(config),
                        COMPOSE_PROJECT_NAME=project,DB_PASSWORD=password,LLMS_TEAM_DB='1')
        def compose(*args):
            return sp.check_output(['docker','compose',*args],cwd=folder,
                                   env={**runtime,**settings},text=True,timeout=60).strip()

        service = sp.Popen(['podman','system','service','--time=0',settings['DOCKER_HOST']],
                           env=runtime,stdout=sp.DEVNULL)
        try:
            for _ in range(100):
                if socket.exists(): break
                if service.poll() is not None: raise RuntimeError('Podman недоступен')
                time.sleep(.1)
            else: raise RuntimeError('Нет сокета Podman')
            try:
                compose('up','-d','--pull','never','db')
                host,port = compose('port','db','5432').rsplit(':',1)
                if host!='127.0.0.1' or not port.isdecimal():
                    raise RuntimeError('Порт PostgreSQL не изолирован')
                for _ in range(60):
                    try:
                        compose('exec','-T','db','pg_isready','-q','-h','127.0.0.1','-U','lms')
                        break
                    except sp.CalledProcessError:
                        time.sleep(.5)
                else: raise RuntimeError('PostgreSQL не готов')
                yield dict(settings,AUTH_TEST_DATABASE_URL=
                           f'postgres://lms:{password}@127.0.0.1:{port}/postgres?sslmode=disable')
            finally:
                compose('down','-v')
        finally:
            service.terminate()
            try: service.wait(timeout=5)
            except sp.TimeoutExpired:
                service.kill()
                service.wait()


def doctor():
    for tool in ('git','codex','agtermctl','go','node','npm','docker'):
        print(tool,shutil.which(tool) or 'не найден')
    print('Admin dependencies',Path('admin/node_modules/.bin/vite').exists())
    print('Playwright',Path('admin/node_modules/playwright').exists())
    if local_db():
        print('PostgreSQL 17 (Podman)',shutil.which('podman'))
        print('AUTH_TEST_DATABASE_URL и LLMS_TEAM_DB=1 назначаются на время проверок')
        return
    print('AUTH_TEST_DATABASE_URL',bool(os.getenv('AUTH_TEST_DATABASE_URL')))
    print('Compose checks',os.getenv('LLMS_TEAM_DB')=='1')


def copy_sources(root):
    names = sp.check_output(['git','ls-files','-z','--cached','--others','--exclude-standard'])
    for name in set(names.split(b'\0'))-{b''}:
        src = Path(os.fsdecode(name))
        if src.is_symlink() or not src.is_file() or src.name.startswith('.env'):
            continue
        dest = root/src
        dest.parent.mkdir(parents=True,exist_ok=True)
        shutil.copy2(src,dest)
    deps = Path('admin/node_modules')
    if deps.is_dir():
        (root/deps).symlink_to(deps.resolve(),target_is_directory=True)


def run(folder, checks, deadline=None):
    pending = list(checks)
    evidence = {}
    wanted = set(checks)
    if wanted.intersection(BROWSERS):
        wanted.add('admin.build')
    if not wanted.intersection(COMMANDS):
        return pending, evidence
    database = postgres() if local_db() and wanted & DB_CHECKS else nullcontext({})
    with database as db, tempfile.TemporaryDirectory(prefix='llms-check-') as tmp:
        root = Path(tmp)
        copy_sources(root)
        for key,cmd in COMMANDS.items():
            if key not in wanted:
                continue
            if (folder/'stop').exists():
                raise SystemExit('Остановлено')
            env = dict(clean_env(),GOPROXY='off',GOTOOLCHAIN='local',TMPDIR=tmp,
                       TEAM_NO_REGISTER='1',npm_config_offline='true',PYTHONDONTWRITEBYTECODE='1')
            cwd = Path.cwd() if key=='team.test' else root
            if key.startswith('api.'):
                cwd = root/'api'
            if key=='admin.build':
                cwd = root/'admin'
                if not (cwd/'node_modules/.bin/vite').exists():
                    evidence[key]='Нет зависимостей Admin'
                    continue
            if key in BROWSERS and (evidence.get('admin.build')!='PASS' or
                                    not (root/'admin/node_modules/playwright').exists()):
                evidence[key]='Нужны сборка Admin и Playwright'
                continue
            if key=='api.integration':
                url = db.get('AUTH_TEST_DATABASE_URL') or os.getenv('AUTH_TEST_DATABASE_URL')
                if not url:
                    evidence[key]='Нет AUTH_TEST_DATABASE_URL'
                    continue
                env['AUTH_TEST_DATABASE_URL'] = url
            if key.startswith('db.'):
                if (not db and os.getenv('LLMS_TEAM_DB')!='1') or not shutil.which('docker'):
                    evidence[key]='Нужны Docker и LLMS_TEAM_DB=1'
                    continue
                # Compose exec uses the running service. No application password needed.
                env.update(DB_PASSWORD='unused',AUTH_ALLOWED_ORIGINS='http://localhost:8082')
                if db:
                    env.update({k:v for k,v in db.items() if k!='AUTH_TEST_DATABASE_URL'})
                    env.pop('DOCKER_CONTEXT',None)
            limit = options['testing']['check_timeout']
            timeout = min(limit,deadline-time.time()) if deadline else limit
            if timeout <= 0:
                raise SystemExit('Истёк общий срок задачи')
            try:
                result = sp.run(cmd,cwd=cwd,env=env,stdout=sp.PIPE,stderr=sp.STDOUT,
                                timeout=timeout,text=True,errors='replace')
            except (FileNotFoundError,sp.TimeoutExpired) as exc:
                evidence[key]=type(exc).__name__+' '+cmd[0]
                continue
            if deadline and time.time() >= deadline:
                raise SystemExit('Истёк общий срок задачи')
            output = result.stdout
            for var in ('DB_PASSWORD','AUTH_TEST_DATABASE_URL'):
                secret = db.get(var) or os.getenv(var)
                if secret:
                    output = output.replace(secret,'[hidden]')
            with (folder/'gui.log').open('a') as log:
                print(key,CASES[key],output,sep='\n',file=log)
            if result.returncode:
                if any(msg in output for msg in ('Executable doesn’t exist',"Executable doesn't exist",
                        'Cannot connect to the Docker daemon','is not running','module lookup disabled',
                        'requires go >=','browserType.launch: Host system is missing dependencies')):
                    evidence[key]='Недоступно окружение, см. gui.log'
                    continue
                evidence['failure']=key+'\n'+output[-2000:]
                break
            if key=='api.integration' and '--- PASS: TestPostgresSessions ' not in output:
                evidence[key]='Нет подтверждения TestPostgresSessions'
                continue
            evidence[key]='PASS'
            if key in pending:
                pending.remove(key)
    return pending,evidence


def tester_env(cwd):
    return {'GOCACHE':str(cwd/'go')}
