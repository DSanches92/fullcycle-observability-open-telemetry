# Clima por CEP com Observabilidade

*Sistema distribuído em Go com OpenTelemetry e Zipkin — Go Expert*

---

## Objetivo

Desenvolver um sistema distribuído em Go composto por dois microsserviços (**Serviço A** e **Serviço B**) que cooperam para consultar o clima de uma cidade baseada no CEP. O diferencial deste desafio é a implementação de **Observabilidade** utilizando **OpenTelemetry (OTEL)** e **Zipkin** para realizar o rastreamento distribuído (*Distributed Tracing*) das requisições.

---

## Como Rodar

### Pré-requisitos

- Docker e Docker Compose instalados
- Chave de API do WeatherAPI (gratuita em https://www.weatherapi.com/)

### 1. Configurar variável de ambiente

Copie o arquivo de exemplo e edite com sua chave:

```bash
cp .env.example .env
# Edite .env e coloque sua WEATHER_API_KEY
```

### 2. Subir o ambiente

```bash
docker compose up --build -d
```

Isso iniciará:
- **Serviço A** (porta 8080) - Recebe requisições de CEP
- **Serviço B** (porta 8081) - Orquestra busca de cidade e clima
- **OTEL Collector** (portas 4317/4318) - Coleta traces via OTLP
- **Zipkin** (porta 9411) - Interface de visualização de traces

### 3. Fazer uma requisição

```bash
curl -X POST http://localhost:8080/cep \
  -H "Content-Type: application/json" \
  -d '{"cep": "29902555"}'
```

**Resposta de sucesso (200):**
```json
{
  "city": "Vitória",
  "temp_C": 28.5,
  "temp_F": 83.3,
  "temp_K": 301.65
}
```

**Erros possíveis:**
- `422 - invalid zipcode` - CEP com formato inválido (não tem 8 dígitos)
- `404 - can not find zipcode` - CEP não encontrado no ViaCEP
- `500` - WEATHER_API_KEY não configurada

### 4. Acessar o Zipkin

Abra no navegador: **http://localhost:9411**

No Zipkin você verá o trace distribuído completo:
1. **service-a** - Recebe a requisição, valida CEP, faz forward para service-b
2. **service-b** - Busca cidade no ViaCEP (span `viacep-lookup`), busca temperatura no WeatherAPI (span `weatherapi-lookup`)

### 5. Parar o ambiente

```bash
docker compose down
```

---

## Arquitetura do sistema

O sistema é composto por:

1. **Serviço A (Input):** Recebe a requisição do usuário, valida o CEP e encaminha para o Serviço B.
2. **Serviço B (Orquestração):** Recebe o CEP, identifica a cidade, consulta a temperatura e realiza as conversões.
3. **OTEL + Zipkin:** Infraestrutura de coleta e visualização dos traços.

---

## Requisitos técnicos: Serviço A (Input)

Este serviço é a porta de entrada. Ele deve ser exposto via HTTP e comunicar-se com o Serviço B.

- **Endpoint:** Deve aceitar requisições via POST.
- **Payload de entrada:** O corpo da requisição deve seguir o formato JSON:
  ```JSON
  {
    "cep": "29902555"
  }
  ```
- **Validação:**
  - O CEP deve ser recebido como *String*.
  - O CEP deve conter exatamente **8 dígitos**.
- **Comportamento:**
  - **Válido:** Encaminha a requisição para o Serviço B via HTTP.
  - **Inválido:** Se o CEP não tiver 8 dígitos ou não for string, retornar:
    - **Código HTTP:** *422*
    - **Mensagem:** *invalid zipcode*

---

## Requisitos técnicos: Serviço B (Orquestração)

Este serviço é responsável pela lógica de negócio.

- **Entrada:** Recebe um CEP válido de 8 dígitos (enviado pelo Serviço A).
- **Localização:** Consulta uma API externa (como [ViaCEP](https://viacep.com.br/)) para obter o nome da cidade.
- **Clima:** Consulta uma API externa (como [WeatherAPI](https://www.weatherapi.com/)) para obter a temperatura atual da cidade.
- **Conversão:** Retorna a temperatura formatada em Celsius, Fahrenheit e Kelvin.
- **Respostas (Output):**
  - Sucesso - **200 OK**
    - Deve retornar a cidade e as temperaturas formatadas:
      ```JSON
      {
        "city": "São Paulo",
        "temp_C": 28.5,
        "temp_F": 83.3,
        "temp_K": 301.65
      }
      ```
  - **Erros:**
    | Status | Mensagem             | Quando ocorre                               |
    |:------:|:--------------------:|---------------------------------------------|
    | 422    | invalid zipcode      | CEP com formato inválido                    |
    | 404    | can not find zipcode | CEP com formato correto, mas não encontrado |

---

## Requisitos de observabilidade (OTEL + Zipkin)

Você deve instrumentar ambos os serviços para garantir o rastreamento completo da requisição.

- **Tracing distribuído:** Implemente o tracing de forma que seja possível visualizar no Zipkin o fluxo completo:
  `Request → Serviço A → Serviço B`
- **Spans específicos:** Além do tracing automático das requisições web, você deve criar Spans manuais para medir o tempo de resposta de:
  - Busca de CEP (API externa de localização).
  - Busca de temperatura (API externa de clima).
- **Infraestrutura:** Utilize um **OTEL Collector** para receber os dados dos serviços e enviá-los ao Zipkin.

---

## Dicas e fórmulas

### APIs sugeridas

- [ViaCEP](https://viacep.com.br/) - localização
- [WeatherAPI](https://www.weatherapi.com/) - clima

### Fórmulas de conversão

- Celsius para Fahrenheit: *F = C × 1.8 + 32*
- Celsius para Kelvin: *K = C + 273*

---

## Infraestrutura e entrega

### Requisitos de Docker

O projeto deve ser totalmente executável via **Docker Compose**. O arquivo `docker-compose.yaml` deve subir:

1. Serviço A
2. Serviço B
3. OTEL Collector
4. Zipkin

### Entregável

- **Docker Compose:** Arquivo configurado para rodar todo o ecossistema.
- **O arquivo `README` deve conter:**
  - Instruções de como realizar a requisição `POST` no Serviço A.
  - Instruções de como acessar o Zipkin para visualizar os traços.
