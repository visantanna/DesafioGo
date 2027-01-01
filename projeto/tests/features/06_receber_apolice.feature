# language: pt
Funcionalidade: Receber a apólice emitida
  As mensagens chegam pelo tópico insurance-policy-created.

  Cenário: 1. Emitir apólice da última cotação
    Dado que existe uma cotação
    Quando o serviço de apólices emite a apólice 756969 para ela
    Então ela passa a ter a apólice 756969

  Cenário: 2. Consultar a apólice vinculada (200)
    Dado que existe uma cotação
    E que ela já tem a apólice 756969
    Quando consulto a cotação
    Então recebo o status 200
    E a resposta repete os dados enviados e traz um ID
    E a resposta traz a apólice 756969

  Cenário: 3. Mesma apólice repetida é ignorada
    Dado que existe uma cotação
    E que ela já tem a apólice 756969
    Quando o serviço de apólices emite a apólice 756969 para ela
    Então as apólices seguintes continuam sendo processadas
    E a cotação não é alterada

  Cenário: 4. Outra apólice para a mesma cotação é descartada
    Dado que existe uma cotação
    E que ela já tem a apólice 756969
    Quando o serviço de apólices emite a apólice 111111 para ela
    Então as apólices seguintes continuam sendo processadas
    E a cotação não é alterada

  Cenário: 5. Cotação inexistente é descartada
    Quando o serviço de apólices emite a apólice 222222 para a cotação 999999999
    Então as apólices seguintes continuam sendo processadas

  Cenário: 6. Evento inválido é descartado
    Quando o serviço de apólices publica o texto "isto não é JSON"
    Então as apólices seguintes continuam sendo processadas
