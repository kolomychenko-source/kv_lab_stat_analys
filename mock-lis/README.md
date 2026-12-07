# mock-lis — тестовый API ЛИС

Имитирует `GET /api/v1/query` ЛИС: методы `get_lis_tests`, `get_lis_equipment` (справочник приборов, `OnlyActive`, `Search`), `get_lis_test_stats_by_sex_age` (с необязательным `EquipmentId` — числовой id прибора из справочника) и `get_lis_qc_data` (контроль качества: `TestCode`, `DateFrom`, `DateTo` обязательны, `EquipmentId` необязателен; 2 уровня, 1–2 постановки в день)
(формат ответа — как в реальной ЛИС). Данные детерминированные (одинаковы при повторных запросах),
в каждой 4-й ISO-неделе (номер недели кратен 4) значения смещены вверх на ~12 %, чтобы был виден анализ сдвигов.

Формат — текущий KVAPI: `filterParams` объектом, `values[].equipment`, `byEquipment[]` с `equipmentId`. Приборы:
«Mindray BS800» (id 67097919, ~70 % результатов), «Mindray Cl2000Bs800» (id 102557306, ~20 %) и
«Mindray BS800.» (id 103842204, ~10 %, значения смещены вверх на 6 % — для проверки разбивки по анализаторам). Коды приборов: 31, 47, 48 (в `EquipmentId` передаётся id, не код); в справочнике также есть отключённый прибор и прибор без результатов.

В `values[]` передаётся `done_date` (дата и время выполнения, `YYYY-MM-DDTHH:MM:SS`).

Заглушка складской системы (проверка остатков предыдущего лота реагента): `GET /stock?lot=&article=&equipmentId=` с `Authorization: Bearer <ключ>` →
`{"available":bool,"quantity":n,"packages":[{"packageNo":...}]}`; лоты, оканчивающиеся на `-OLD`, считаются оставшимися на складе.
В «Настройки → Реагенты и склад» указать `http://mock-lis:8080/stock` и любой токен.

Локально: `cd mock-lis && go run .` → `http://localhost:8080/api/v1/query?method=get_lis_tests&Search=`

Переменные: `MOCK_LIS_ADDR` (по умолчанию `:8080`), `MOCK_LIS_API_KEY` (если задан — проверяется заголовок
`Authorization: Bearer <ключ>`, иначе принимается любой ключ).

В docker: `docker compose -f docker-compose.yml -f docker-compose.mock.yml up -d --build`,
затем в «Администрирование → Настройки → API ЛИС» указать адрес `http://mock-lis:8080/api/v1/query` (полный URL эндпоинта, не просто `http://mock-lis:8080`) и любой API-ключ.
