# Проверка KuSeg на локальном Kubernetes

В стенде `kind-kuseg-lab` один узел и отдельное пространство имён `kuseg-test`. Оба клиента раз в 10 секунд обращаются к Service `api` и проверяют текст ответа `kuseg-ok`. Для `web` адрес задан в переменной окружения, для `guest` он записан в команде контейнера. Так можно проверить, замечает ли KuSeg связь, которую пропустил анализ конфигурации.

## Работающий стенд

Откройте [KuSeg](http://127.0.0.1:8088/), выберите **Импорт → Kubernetes → Загрузить снимок → Трафик**. Уже на графе [распознаются API и два клиента](screenshots/recognition.png). После загрузки данных закройте окно трафика и откройте **Рекомендации**. Скриншоты [трафика](screenshots/traffic.png) и [рекомендаций](screenshots/review.png) сделаны на стенде.

| Соединение | Граф по конфигурации | HTTP и conntrack | Прогноз с черновиком Ingress для api |
|---|---|---|---|
| web → api, TCP 8080 | есть | ответ получен | разрешено |
| guest → api, TCP 8080 | нет | ответ получен | запрещено |

В исходном состоянии NetworkPolicy в тестовом пространстве нет. Сам факт обращения не определяет, нужен ли доступ пользователю. Проверьте назначение `guest` перед изоляцией. Для проверки блокировки после применения правила нужны новые запросы. Прошлые соединения могут некоторое время оставаться в conntrack.

Из каталога KuSeg запустите проверку, когда все три пода готовы и сборщик получил свежий снимок. Требуются Python 3 и kubectl.

```sh
KUSEG_WRITE_TOKEN_FILE="$HOME/.config/kuseg/write-token" python3 lab/verify.py
```

Тест проверяет профиль API, обе обнаруженные связи в начальном снимке conntrack за последнюю минуту, читает последнюю запись каждого клиента за 30 секунд, сверяет граф с трафиком и рассчитывает эффект черновика. Если задан путь к ключу, тест дополнительно отправляет план на серверный dry-run и проверяет, что список политик остался пустым. Без ключа эта часть пропускается. Подтверждение записи тест не вызывает.

## Создание отдельного стенда с нуля

Ниже приведены команды для macOS с Colima, Docker CLI, kind и kubectl. Выполняйте их только для нового стенда. Для уже работающего стенда этот раздел пропустите. Все команды выполняются в каталоге KuSeg.

```sh
export LAB="$HOME/.config/kuseg/lab"
export DOCKER_CONTEXT=colima-kuseg-lab KUBECONFIG="$LAB/config"
mkdir -p -m 700 "$LAB"
colima start kuseg-lab --runtime docker --cpu 2 --memory 3.5 --disk 18 --activate=false --mount none --ssh-config=false --binfmt=false
kind create cluster --name kuseg-lab --image kindest/node:v1.35.0 --kubeconfig "$LAB/config" --wait 240s
kubectl config set-context kind-kuseg-lab --namespace=kuseg-test
```

Для исполнения [NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/) установлен [kube-network-policies](https://github.com/kubernetes-sigs/kube-network-policies) как привилегированный DaemonSet в kube-system. В файле установки тега v1.1.3 указан образ v1.1.2. На стенде версия образа закреплена на v1.1.3. Перед установкой проверьте манифест.

```sh
curl -fsSL https://raw.githubusercontent.com/kubernetes-sigs/kube-network-policies/v1.1.3/install.yaml -o "$LAB/install.yaml"
sed 's/kube-network-policies:v1.1.2/kube-network-policies:v1.1.3/' "$LAB/install.yaml" > "$LAB/netpol.yaml"
cat "$LAB/netpol.yaml"
```

Следующие команды устанавливают сетевой компонент и запускают тестовые приложения в новом кластере.

```sh
kubectl --context kind-kuseg-lab apply -f "$LAB/netpol.yaml"
kubectl --context kind-kuseg-lab -n kube-system rollout status ds/kube-network-policies
kubectl --context kind-kuseg-lab apply -f lab/workloads.yaml
kubectl --context kind-kuseg-lab -n kuseg-test rollout status deployment --timeout=180s
```

## Повторный запуск

На созданном стенде работают сеансы tmux `kuseg-lab-traffic` и `kuseg-lab-ui`. Если они остановлены, запустите профиль командой `colima start kuseg-lab --activate=false`. Для запуска сборщика и приложения в двух терминалах выполните в каждом из них следующие команды.

```sh
export LAB="$HOME/.config/kuseg/lab"
export DOCKER_CONTEXT=colima-kuseg-lab KUBECONFIG="$LAB/config"
export KUSEG_CONTEXT=kind-kuseg-lab KUSEG_TRAFFIC_DIR="$LAB/traffic"
```

В первом терминале запустите сборщик.

```sh
python3 scripts/observe-kind.py --context "$KUSEG_CONTEXT" --namespace kuseg-test --directory "$KUSEG_TRAFFIC_DIR" --interval 30
```

Во втором запустите KuSeg. Для сборки интерфейса и настройки ключа см. [инструкцию проекта](../README.md). При отсутствии ключа запись отключена.

```sh
export KUSEG_WRITE_TOKEN_FILE="$HOME/.config/kuseg/write-token" KUSEG_NODE_STATS=1
go run ./cmd/kuseg -addr 127.0.0.1:8088
```

Для остановки завершите сборщик и KuSeg через Ctrl+C в соответствующих терминалах или сеансах tmux. Затем выполните `colima stop kuseg-lab`. Данные стенда сохранятся.

## Стенд с намеренно неверными правилами

`lab/bad.yaml` создаёт в том же кластере пространство имён `kuseg-bad`:

| Правило | Ошибка | Что покажет KuSeg |
|---|---|---|
| `bad-web` | Ingress `{}` и Egress `0.0.0.0/0` без портов | высокие замечания в **Рекомендациях**, для `web → api` итог «Неизвестно» |
| `bad-db-ingress` | Ingress в `db` разрешает только `app: web` | `api → db:5432` в **Достижимости** запрещён, хотя есть в графе по `DB_URL` |
| нет политик у `api`, `cache`, `guest` | отсутствие изоляции | замечания и черновики Ingress/Egress для `api` и Ingress для `cache` |
| `guest` без адресов в env | скрытая связь `guest → api:8080` и `guest → cache:6379` | пунктирные связи в **Трафике**, «Связь отсутствует в графе» в проверке по трафику |

```sh
export DOCKER_CONTEXT=colima-kuseg-lab KUBECONFIG="$HOME/.config/kuseg/lab/config"
kubectl --context kind-kuseg-lab apply -f lab/bad.yaml
python3 scripts/observe-kind.py --context kind-kuseg-lab --namespace kuseg-bad --directory "$HOME/.config/kuseg/lab/traffic" --interval 30
```

Для применения черновиков в **Рекомендациях** они закрывают `guest → api` и `guest → cache`, но не исправляют `bad-db-ingress`: для этого нужно отредактировать или удалить правило с неверным селектором. На этом стенде KuSeg дополнительно показывает `api → db:5432` в разделе **Связи из графа запрещены политиками**, а `web → api` оценивается как разрешённая благодаря адресам подов из снимка.

### Исправленное состояние

`lab/fixed.yaml` заменяет неверные правила на минимальные разрешения с общим `default-deny` и отдельным разрешением DNS. Команды выполняются в каталоге KuSeg:

```sh
export DOCKER_CONTEXT=colima-kuseg-lab KUBECONFIG="$HOME/.config/kuseg/lab/config"
kubectl --context kind-kuseg-lab -n kuseg-bad delete networkpolicy --all
kubectl --context kind-kuseg-lab apply -f lab/fixed.yaml
```

После нескольких минут ожидания истечения старых записей conntrack и нового замера сборщика снимок `kuseg-bad` не содержит замечаний и запрещённых связей. `web → api:8080`, `api → db:5432` и `api → cache:6379` разрешены и подтверждены трафиком, а `guest` не получает доступа. Попытки `guest` отклоняются и не появляются в conntrack как установленные соединения.
