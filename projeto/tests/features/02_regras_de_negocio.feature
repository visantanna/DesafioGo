# language: pt
Funcionalidade: Rejeitar cotações fora das regras da oferta

  Cenário: Produto deve existir (422)
    Dado uma cotação válida, exceto por:
      | product_id | "9b2da7cc-b367-4196-8a78-9cfeec21f587" |
      | offer_id   | "fdc56d77-348c-4bf0-908f-22d402ee715c" |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo      | mensagem               |
      | product_id | produto não encontrado |

  Cenário: Produto deve estar ativo (422)
    Dado uma cotação válida, exceto por:
      | product_id | "2b2da7cc-b367-4196-8a78-9cfeec21f587" |
      | offer_id   | "ddc56d77-348c-4bf0-908f-22d402ee715c" |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo      | mensagem        |
      | product_id | produto inativo |

  Cenário: Oferta deve existir (422)
    Dado uma cotação válida, exceto por:
      | offer_id | "0dc56d77-348c-4bf0-908f-22d402ee715c" |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo    | mensagem              |
      | offer_id | oferta não encontrada |

  Cenário: Oferta deve estar ativa (422)
    Dado uma cotação válida, exceto por:
      | offer_id | "bdc56d77-348c-4bf0-908f-22d402ee715c" |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo    | mensagem       |
      | offer_id | oferta inativa |

  Cenário: Oferta deve pertencer ao produto (422)
    Dado uma cotação válida, exceto por:
      | offer_id | "edc56d77-348c-4bf0-908f-22d402ee715c" |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo    | mensagem                                 |
      | offer_id | oferta não pertence ao produto informado |

  Cenário: Cobertura deve constar na oferta (422)
    Dado uma cotação válida, exceto por:
      | coverages | {"Alagamento": 250000.00, "Desastres naturais": 500000.00, "Responsabiliadade civil": 75000.00} |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo                | mensagem                           |
      | coverages.Alagamento | cobertura não disponível na oferta |

  Cenário: Cobertura deve respeitar o valor máximo (422)
    Dado uma cotação válida, exceto por:
      | coverages             | {"Incêndio": 500000.01, "Desastres naturais": 500000.00, "Responsabiliadade civil": 75000.00} |
      | total_coverage_amount | 1075000.01                                                                                    |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo              | mensagem                           |
      | coverages.Incêndio | valor acima do máximo de 500000.00 |

  Cenário: Assistência deve constar na oferta (422)
    Dado uma cotação válida, exceto por:
      | assistances | ["Encanador", "Eletricista", "Guincho"] |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo       | mensagem                                       |
      | assistances | assistência "Guincho" não disponível na oferta |

  Cenário: Prêmio abaixo do mínimo (422)
    Dado uma cotação válida, exceto por:
      | total_monthly_premium_amount | 49.99 |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo                        | mensagem                              |
      | total_monthly_premium_amount | valor deve estar entre 50.00 e 100.74 |

  Cenário: Prêmio acima do máximo (422)
    Dado uma cotação válida, exceto por:
      | total_monthly_premium_amount | 100.75 |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo                        | mensagem                              |
      | total_monthly_premium_amount | valor deve estar entre 50.00 e 100.74 |

  Cenário: Total deve ser a soma das coberturas (422)
    Dado uma cotação válida, exceto por:
      | total_coverage_amount | 825000.01 |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo                 | mensagem                                             |
      | total_coverage_amount | valor difere da soma das coberturas, que é 825000.00 |

  Cenário: Várias regras violadas de uma vez (422)
    Dado uma cotação válida, exceto por:
      | coverages                    | {"Alagamento": 250000.00, "Desastres naturais": 500000.00, "Responsabiliadade civil": 75000.00} |
      | assistances                  | ["Encanador", "Eletricista", "Guincho"]                                                         |
      | total_monthly_premium_amount | 10.00                                                                                           |
      | total_coverage_amount        | 1.00                                                                                            |
    Quando envio a cotação
    Então recebo o status 422
    E as violações são:
      | campo                        | mensagem                                             |
      | coverages.Alagamento         | cobertura não disponível na oferta                   |
      | assistances                  | assistência "Guincho" não disponível na oferta       |
      | total_monthly_premium_amount | valor deve estar entre 50.00 e 100.74                |
      | total_coverage_amount        | valor difere da soma das coberturas, que é 825000.00 |
