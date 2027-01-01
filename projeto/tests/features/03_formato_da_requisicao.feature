# language: pt
Funcionalidade: Rejeitar requisições malformadas

  Cenário: JSON deve ser válido (400)
    Dado uma cotação com o corpo:
      """
      { "product_id":
      """
    Quando envio a cotação
    Então recebo o status 400
    E o código do erro é "MALFORMED_JSON"

  Cenário: Campos são obrigatórios (400)
    Dado uma cotação com o corpo:
      """
      {}
      """
    Quando envio a cotação
    Então recebo o status 400
    E as violações são:
      | campo                        | mensagem          |
      | assistances                  | campo obrigatório |
      | category                     | campo obrigatório |
      | coverages                    | campo obrigatório |
      | customer                     | campo obrigatório |
      | offer_id                     | campo obrigatório |
      | product_id                   | campo obrigatório |
      | total_coverage_amount        | campo obrigatório |
      | total_monthly_premium_amount | campo obrigatório |

  Cenário: IDs devem ser UUID (400)
    Dado uma cotação válida, exceto por:
      | product_id | "123" |
    Quando envio a cotação
    Então recebo o status 400
    E as violações são:
      | campo      | mensagem                |
      | product_id | deve ser um UUID válido |

  Cenário: Tipo do campo deve ser o esperado (400)
    Dado uma cotação válida, exceto por:
      | category | 10 |
    Quando envio a cotação
    Então recebo o status 400
    E as violações são:
      | campo    | mensagem              |
      | category | tipo de dado inválido |

  Cenário: Valor não pode ser negativo (400)
    Dado uma cotação válida, exceto por:
      | total_monthly_premium_amount | -75.25 |
    Quando envio a cotação
    Então recebo o status 400
    E as violações são:
      | campo                        | mensagem                                                   |
      | total_monthly_premium_amount | deve ser um valor não negativo com até duas casas decimais |

  Cenário: Valor deve ter até duas casas decimais (400)
    Dado uma cotação válida, exceto por:
      | total_monthly_premium_amount | 75.255 |
    Quando envio a cotação
    Então recebo o status 400
    E as violações são:
      | campo                        | mensagem                                                   |
      | total_monthly_premium_amount | deve ser um valor não negativo com até duas casas decimais |
