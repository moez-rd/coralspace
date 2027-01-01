{{ config(materialized='incremental', unique_key='order_id', incremental_strategy='merge') }}

select
    orders.id as order_id,
    orders.customer_id,
    orders.status,
    orders.ordered_at,
    sum(items.quantity)::bigint as items,
    sum(items.quantity * products.price)::decimal(18, 2) as total
from {{ source('raw', 'orders') }} as orders
join {{ source('raw', 'order_items') }} as items on items.order_id = orders.id
join {{ source('raw', 'products') }} as products on products.id = items.product_id
{% if is_incremental() %}
-- Again the last week: its orders may have another status by now.
where orders.ordered_at >= (select max(ordered_at) - interval 7 days from {{ this }})
{% endif %}
group by all
