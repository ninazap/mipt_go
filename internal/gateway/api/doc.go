// Package api - HTTP-слой Gateway.
//
// Пакет принимает HTTP-запросы, проверяет JWT, валидирует входные данные
// и вызывает внутренние gRPC-сервисы Ledger и Auth. HTTP-контракт описан
// в docs/api-contract.md, gRPC-контракты - в пакетах contracts/ledgerpb
// и contracts/authpb.
//
// Зависимости обработчиков ограничены узкими интерфейсами LedgerClient
// и AuthClient, поэтому HTTP-слой тестируется без запуска gRPC-серверов.
package api
