# language: pt
Funcionalidade: Consultar uma cotação

  Cenário: Cotação existente (200)
    Dado que existe uma cotação
    Quando consulto a cotação
    Então recebo o status 200
    E a resposta repete os dados enviados e traz um ID
    E a cotação ainda não tem apólice

  Cenário: Cotação deve existir (404)
    Dado o ID de cotação "999999999"
    Quando consulto a cotação
    Então recebo o status 404
    E o código do erro é "QUOTE_NOT_FOUND"

  Cenário: ID deve ser numérico (400)
    Dado o ID de cotação "abc"
    Quando consulto a cotação
    Então recebo o status 400
    E o código do erro é "INVALID_ID"

  Cenário: ID deve ser positivo (400)
    Dado o ID de cotação "0"
    Quando consulto a cotação
    Então recebo o status 400
    E o código do erro é "INVALID_ID"
