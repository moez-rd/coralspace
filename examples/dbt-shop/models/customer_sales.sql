select
    customers.id as customer_id,
    customers.name,
    customers.city,
    count(orders.order_id) as orders,
    coalesce(sum(orders.total), 0)::decimal(18, 2) as total
from {{ source('raw', 'customers') }} as customers
left join {{ ref('order_totals') }} as orders
    on orders.customer_id = customers.id and orders.status <> 'cancelled'
group by all
