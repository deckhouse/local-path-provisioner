---
title: "Модуль local-path-provisioner: FAQ"
description: "Ответы на частые вопросы о модуле local-path-provisioner в Deckhouse Platform: Prometheus на локальных дисках, смена пути томов, вывод из кластера узла с томами, `fsGroup` пода на томе и обновление на Deckhouse Platform 1.79."
weight: 55
---

## Как хранить данные Prometheus на локальных дисках?

Чтобы хранить данные Prometheus на локальных дисках узлов, где он запущен, выполните следующие шаги:

1. Создайте LocalPathProvisioner.
   В `nodeGroups` укажите группу узлов, где запущены поды Prometheus, в `path` — директорию на узлах для данных:

   ```yaml
   apiVersion: deckhouse.io/v1alpha1
   kind: LocalPathProvisioner
   metadata:
     name: localpath-system
   spec:
     nodeGroups:
     - system
     path: "/opt/local-path-provisioner"
   ```

1. В настройках модуля `prometheus` укажите имя нового StorageClass в параметрах [`storageClass`](/modules/prometheus/configuration.html#parameters-storageclass)
   и [`longtermStorageClass`](/modules/prometheus/configuration.html#parameters-longtermstorageclass):

   ```yaml
   storageClass: localpath-system
   longtermStorageClass: localpath-system
   ```

1. Дождитесь перезапуска подов Prometheus.

## Что происходит с существующими томами при изменении пути томов?

Новые тома создаются в новом `path`, а тома, созданные раньше, остаются в старой директории.

При `reclaimPolicy: Delete` директорию удалённого тома удаляет вспомогательный под, и для этого он монтирует старый путь.
Когда Pod Security Standards в системных неймспейсах не только предупреждают о нарушениях, но и отклоняют поды,
SecurityPolicyException `helper-<NAME>` разрешает только текущий путь, где `<NAME>` — имя объекта LocalPathProvisioner.
Тогда вспомогательный под для старого тома отклоняется: PersistentVolume остаётся в статусе `Released`, а его данные — на узле.
При `reclaimPolicy: Retain`, который действует по умолчанию, вспомогательный под при удалении не запускается, и это ограничение не действует.

Перед изменением `path` удалите PersistentVolumeClaim томов, созданных в старом пути.
Если после изменения такой том остался в статусе `Released`, удалите его директорию на узле, а затем сам PersistentVolume.

## Как вывести из кластера узел с томами?

Том модуля — директория на узле, где он создан, и под, который использует том, работает только на этом узле. Модуль не переносит тома на другие узлы, поэтому том доступен, только пока его узел находится в кластере. Данные тома теряются при переустановке ОС на сервере узла, при очистке или повторном использовании его дисков, а также при удалении виртуальной машины узла вместе с дисками.

Вытеснение подов с узла (drain) и перезагрузка узла данные сохраняют. После drain под с томом на узле остаётся в статусе `Pending`, пока с узла не снят запрет на размещение подов (uncordon).

Чтобы вывести из кластера узел с томами, выполните следующие шаги:

1. Получите список PersistentVolume модуля на узле и привязанных к ним PersistentVolumeClaim:

   ```shell
   d8 k get pv -o json | jq -r --arg node <node-name> '.items[] | select(.metadata.annotations["local.path.provisioner/selected-node"] == $node) | [.metadata.name, .spec.storageClassName, (.spec.claimRef.namespace // "") + "/" + (.spec.claimRef.name // ""), .status.phase] | @tsv'
   ```

1. Скопируйте данные нужных томов с узла: средствами приложения, например репликацией базы данных, или восстановлением из резервной копии на другом узле.
   Чтобы скопировать том как набор файлов, сначала остановите приложение, которое в него пишет. Данные тома находятся на узле в директории `<PV_NAME>_<NAMESPACE>_<PVC_NAME>` внутри `path` LocalPathProvisioner.
1. Удалите PersistentVolumeClaim томов на узле, пока узел ещё находится в кластере.
   При `reclaimPolicy: Delete` модуль удаляет директорию и PersistentVolume.
   При `reclaimPolicy: Retain`, значении по умолчанию, PersistentVolume и директория остаются: удалите PersistentVolume, а если сервер будет использоваться дальше — и директорию.
1. Выведите узел из кластера, как описано в разделе [«Как вывести из кластера узел с данными томов?»](/modules/node-manager/faq.html#как-вывести-из-кластера-узел-с-данными-томов) документации модуля `node-manager`.

## Как применить `fsGroup` пода к тому?

По умолчанию модуль создаёт PersistentVolume типа `hostPath`. К томам этого типа kubelet не применяет `fsGroup` из `securityContext` пода: директория тома остаётся во владении `root:root` с правами `0777`. Приложение, которому нужна директория данных с группой `fsGroup`, на таком томе может не запуститься.

Чтобы kubelet применял `fsGroup`, создайте том типа `local`: добавьте PersistentVolumeClaim аннотацию `volumeType: local`. При монтировании такого тома kubelet назначает его директории и файлам группу `fsGroup` и ставит директориям бит setgid, поэтому новые файлы получают ту же группу.

Пример `volumeClaimTemplates` для StatefulSet:

```yaml
volumeClaimTemplates:
- metadata:
    name: data
    annotations:
      volumeType: local
  spec:
    accessModes:
    - ReadWriteOnce
    storageClassName: localpath-system
    resources:
      requests:
        storage: 10Gi
```

Учитывайте следующее:

- Аннотация действует только при создании тома, тип существующего PersistentVolume не меняется. Чтобы перевести том на тип `local`, перенесите его данные в новый PersistentVolumeClaim с аннотацией.
- По умолчанию kubelet меняет группу всех файлов тома при каждом монтировании. Для тома с большим числом файлов укажите в `securityContext` пода `fsGroupChangePolicy: OnRootMismatch`: тогда группа меняется, только если она не совпадает у корневой директории тома.

## Что происходит с модулем при обновлении на Deckhouse Platform 1.79?

До Deckhouse Platform 1.79 модуль входил в состав Deckhouse Platform.
При обновлении на 1.79 кластер, где работает встроенный модуль, переходит на этот модуль автоматически:
модуль скачивается из ModuleSource `deckhouse`, и обновление ждёт, пока модуль не станет там доступен.

Объекты LocalPathProvisioner, StorageClass и PersistentVolume сохраняются.
Поды модуля один раз перезапускаются, потому что меняются образ и Secret для загрузки образов.
Пока новые поды не станут `Ready`, тома не создаются и не удаляются.
