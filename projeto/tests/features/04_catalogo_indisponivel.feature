# language: pt
Funcionalidade: Informar a indisponibilidade do catálogo

  Cenário: Catálogo fora do ar (503)
    Dado uma cotação válida, exceto por:
      | product_id | "5b2da7cc-b367-4196-8a78-9cfeec21f587" |
    Quando envio a cotação
    Então recebo o status 503
    E o código do erro é "CATALOG_UNAVAILABLE"
