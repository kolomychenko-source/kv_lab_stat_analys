# mock-lis — тестовый API ЛИС

Имитирует `GET /api/v1/query` ЛИС: методы `get_lis_tests` и `get_lis_test_stats_by_sex_age`
(формат ответа — как в реальной ЛИС). Данные детерминированные (одинаковы при повторных запросах),
в каждой 4-й ISO-неделе (номер недели кратен 4) значения смещены вверх на ~12 %, чтобы был виден анализ сдвигов.

Формат — текущий KVAPI: `filterParams` объектом, `values[].equipment`, `byEquipment[]` с `equipmentId`. Приборы:
«Mindray BS800» (id 67097919, ~70 % результатов), «Mindray Cl2000Bs800» (id 102557306, ~20 %) и
«Mindray BS800.» (id 103842204, ~10 %, значения смещены вверх на 6 % — для проверки разбивки по анализаторам).

Локально: `cd mock-lis && go run .` → `http://localhost:8080/api/v1/query?method=get_lis_tests&Search=`

Переменные: `MOCK_LIS_ADDR` (по умолчанию `:8080`), `MOCK_LIS_API_KEY` (если задан — проверяется заголовок
`Authorization: Bearer <ключ>`, иначе принимается любой ключ).

В docker: `docker compose -f docker-compose.yml -f docker-compose.mock.yml up -d --build`,
затем в «Администрирование → Настройки → API ЛИС» указать адрес `http://mock-lis:8080/api/v1/query` (полный URL эндпоинта, не просто `http://mock-lis:8080`) и любой API-ключ.
